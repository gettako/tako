package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// liveService is a healthy web service with one domain on node-b, and an agent that fails the
// actions starting with *refuse and records the others.
func liveService(t *testing.T) (rig *snapshotRig, id string, refuse func(string), done func() string) {
	rig = newSnapshotRig(t)
	id = rig.service("").ID
	for _, q := range []string{
		"UPDATE services SET type = 'image', image = 'nginx:1', status = 'healthy'",
		"INSERT INTO deployments (id, service_id, status) VALUES ('dep-live', 'srv-b', 'live')",
		"INSERT INTO service_domains (id, service_id, domain, is_primary, port) VALUES ('dom-1', 'srv-b', 'one.example.com', 1, 3000)",
	} {
		if _, err := rig.orch.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var failing string
	var log []string
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		mu.Lock()
		defer mu.Unlock()
		action := task.GetContainerAction().GetAction()
		if action == "" || (failing != "" && strings.HasPrefix(action, failing)) {
			return actionResult(false, "disk full")
		}
		log = append(log, action)
		return actionResult(true, "")
	})
	return rig, id, func(s string) { mu.Lock(); failing = s; mu.Unlock() },
		func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(log, "\n") }
}

func (r *snapshotRig) serviceState(id string) db.Service {
	r.t.Helper()
	srv, err := r.orch.Queries().GetServiceByID(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return srv
}

// #256
func TestStopAndStartSayWhenTheAgentDidNotDoIt(t *testing.T) {
	rig, id, refuse, _ := liveService(t)
	act := func(action string) (int, string) {
		return rig.request(http.MethodPatch, "/api/v1/services/"+id, `{"action":"`+action+`"}`)
	}
	refuse("stop")
	if code, body := act("stop"); code != http.StatusBadGateway || !strings.Contains(body, "disk full") {
		t.Errorf("refused stop = %d %s", code, body)
	}
	if s := rig.serviceState(id).Status; s != "healthy" {
		t.Errorf("status after a refused stop = %s", s)
	}
	refuse("sync-routes")
	if code, body := act("stop"); code != http.StatusBadGateway || !strings.Contains(body, "routes are still there") {
		t.Errorf("stop with stuck routes = %d %s", code, body)
	}
	refuse("start")
	if code, _ := act("start"); code != http.StatusBadGateway {
		t.Errorf("refused start = %d", code)
	}
	if s := rig.serviceState(id).Status; s != "stopped" {
		t.Errorf("status after a refused start = %s", s)
	}
	refuse("")
	if code, body := act("start"); code != http.StatusOK || rig.serviceState(id).Status != "healthy" {
		t.Errorf("start = %d %s", code, body)
	}
	rig.orch.UnregisterAgentSession("node-b")
	if code, _ := act("stop"); code != http.StatusBadGateway || rig.serviceState(id).Status != "healthy" {
		t.Errorf("stop on an offline node = %d", code)
	}
}

// #257
func TestDomainChangesTheNodeMissedAreReportedAndSentLater(t *testing.T) {
	rig, id, refuse, done := liveService(t)
	// A failed deploy leaves the old revision serving, so its domains still change.
	if _, err := rig.orch.DB().Exec("UPDATE services SET status = 'error'"); err != nil {
		t.Fatal(err)
	}
	refuse("sync-routes")
	path := "/api/v1/services/" + id + "/domains"
	code, body := rig.request(http.MethodPost, path, `{"domain":"two.example.com","port":3000}`)
	if code != http.StatusCreated || !strings.Contains(body, "did not update its routes: disk full") {
		t.Fatalf("add = %d %s", code, body)
	}
	var added struct{ ID string }
	if err := json.Unmarshal([]byte(body), &added); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][2]string{{http.MethodPatch, "/" + added.ID + "/primary"}, {http.MethodDelete, "/dom-1"}} {
		if code, body := rig.request(r[0], path+r[1], ""); code != http.StatusOK || !strings.Contains(body, `"warning":"Saved`) {
			t.Errorf("%s %s = %d %s", r[0], r[1], code, body)
		}
	}
	if code, body := rig.request(http.MethodPatch, "/api/v1/services/"+id, `{"domains":[{"domain":"three.example.com","port":3000}]}`); code != http.StatusOK || !strings.Contains(body, `"warning":"Saved`) {
		t.Errorf("replace = %d %s", code, body)
	}

	refuse("")
	rig.orch.ResendPendingRoutes(context.Background(), "node-b")
	sent := done()
	if strings.Count(sent, "sync-routes:") != 1 || !strings.Contains(sent, "three.example.com") || strings.Contains(sent, "one.example.com") {
		t.Fatalf("sent after the reconnect: %s", sent)
	}
	rig.orch.ResendPendingRoutes(context.Background(), "node-b")
	if done() != sent {
		t.Error("routes that arrived were sent again")
	}
}

// #270
func TestMaintenanceIsOnlyOnWhenTheNodeAppliedIt(t *testing.T) {
	rig, id, refuse, done := liveService(t)
	for name, on := range map[string]func(string) (int, string){
		"endpoint": func(v string) (int, string) {
			return rig.request(http.MethodPost, "/api/v1/services/"+id+"/maintenance", `{"enabled":`+v+`}`)
		},
		"patch": func(v string) (int, string) {
			return rig.request(http.MethodPatch, "/api/v1/services/"+id, `{"maintenanceMode":`+v+`}`)
		},
	} {
		refuse("sync-routes")
		if code, body := on("true"); code != http.StatusBadGateway || !strings.Contains(body, "disk full") {
			t.Errorf("%s: refused = %d %s", name, code, body)
		}
		if s := rig.serviceState(id); s.MaintenanceMode != 0 || s.Status != "healthy" {
			t.Errorf("%s: refused, but stored as %d %s", name, s.MaintenanceMode, s.Status)
		}
		refuse("")
		if code, body := on("true"); code != http.StatusOK || !strings.Contains(body, `"status":"maintenance"`) || !strings.Contains(done(), `"maintenanceMode":true`) {
			t.Errorf("%s: on = %d %s", name, code, body)
		}
		refuse("sync-routes")
		if code, _ := on("false"); code != http.StatusBadGateway || rig.serviceState(id).Status != "maintenance" {
			t.Errorf("%s: refused end = %d", name, code)
		}
		refuse("")
		if code, _ := on("false"); code != http.StatusOK || rig.serviceState(id).Status != "healthy" {
			t.Errorf("%s: off = %d", name, code)
		}
	}
}

// #420: Start called the service healthy while visitors still got the maintenance page.
func TestStartAndStopKeepMaintenance(t *testing.T) {
	rig, id, _, done := liveService(t)
	path := "/api/v1/services/" + id
	step := func(body, status string, maintenance bool) string {
		t.Helper()
		before := len(done())
		if code, answer := rig.request(http.MethodPatch, path, body); code != http.StatusOK {
			t.Fatalf("%s = %d %s", body, code, answer)
		}
		_, answer := rig.request(http.MethodGet, path, "")
		var got ServiceResponse
		if err := json.Unmarshal([]byte(answer), &got); err != nil {
			t.Fatal(err)
		}
		if got.Status != status || got.MaintenanceMode != maintenance {
			t.Errorf("after %s: %s, maintenance %v, want %s, %v", body, got.Status, got.MaintenanceMode, status, maintenance)
		}
		return done()[before:]
	}
	step(`{"maintenanceMode":true}`, "maintenance", true)
	step(`{"action":"start"}`, "maintenance", true)
	step(`{"action":"restart"}`, "maintenance", true)
	step(`{"action":"stop"}`, "stopped", true)
	if sent := step(`{"action":"start"}`, "maintenance", true); !strings.Contains(sent, `"maintenanceMode":true`) {
		t.Errorf("start sent %s", sent)
	}
	// A deploy that ends sets the status itself.
	if err := rig.orch.Queries().UpdateServiceStatus(context.Background(), db.UpdateServiceStatusParams{ID: id, Status: "healthy"}); err != nil {
		t.Fatal(err)
	}
	step(`{"name":"web"}`, "maintenance", true)
	if sent := step(`{"maintenanceMode":false}`, "healthy", false); !strings.Contains(sent, "sync-routes") || strings.Contains(sent, `"maintenanceMode":true`) {
		t.Errorf("the end of maintenance sent %s", sent)
	}

	// A stopped service has no route and no running container, whatever the switch says.
	step(`{"action":"stop"}`, "stopped", false)
	for _, on := range []string{"true", "false"} {
		if sent := step(`{"maintenanceMode":`+on+`}`, "stopped", on == "true"); strings.Contains(sent, "sync-routes") {
			t.Errorf("a stopped service got a route: %s", sent)
		}
	}
}

// #422: ranges up to a week were drawn from samples of a few minutes, and an unknown one became 1h.
func TestServiceMetricsOnlyOfferWhatIsKept(t *testing.T) {
	rig, id, _, _ := liveService(t)
	path := "/api/v1/services/" + id + "/metrics"
	for _, q := range []string{"?range=1h", "?range=6h", "?range=24h", "?range=7d", "?range=2h"} {
		if code, body := rig.request(http.MethodGet, path+q, ""); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", q, code, body)
		}
	}
	// A stopped service has no samples, and none are made up.
	if err := rig.orch.Queries().UpdateServiceStatus(context.Background(), db.UpdateServiceStatusParams{ID: id, Status: "stopped"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "?range=15m"} {
		if code, body := rig.request(http.MethodGet, path+q, ""); code != http.StatusOK || strings.TrimSpace(body) != "[]" {
			t.Errorf("%q = %d %s", q, code, body)
		}
	}
}

// #274
func TestReplacingDomainsIsAllOrNothing(t *testing.T) {
	rig, id, _, _ := liveService(t)
	if _, err := rig.orch.Queries().CreateService(context.Background(), db.CreateServiceParams{ID: "other", ProjectID: "proj-b", NodeID: "node-b", Name: "o", Slug: "o", Ports: "[]"}); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.orch.DB().Exec("INSERT INTO service_domains (id, service_id, domain) VALUES ('dom-o', 'other', 'taken.example.com')"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		domains string
		code    int
	}{
		"bad path": {`[{"domain":"new.example.com","path":"no-slash"}]`, http.StatusBadRequest},
		"taken":    {`[{"domain":"new.example.com"},{"domain":"taken.example.com"}]`, http.StatusConflict},
		"twice":    {`[{"domain":"new.example.com"},{"domain":"new.example.com"}]`, http.StatusConflict},
	} {
		code, body := rig.request(http.MethodPatch, "/api/v1/services/"+id, `{"domains":`+c.domains+`}`)
		if code != c.code {
			t.Errorf("%s = %d %s, want %d", name, code, body, c.code)
		}
		doms, err := rig.orch.Queries().ListServiceDomains(context.Background(), id)
		if err != nil || len(doms) != 1 || doms[0].Domain != "one.example.com" {
			t.Fatalf("%s: the domains are now %v, %v", name, doms, err)
		}
	}
}
