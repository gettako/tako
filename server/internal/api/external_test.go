package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// externalRig has the nodes node-b and node-c, and answers for their agents.
type externalRig struct {
	*snapshotRig
	mu     sync.Mutex
	check  string              // the answer to check-upstream
	refuse string              // actions with this prefix fail
	routes map[string]string   // node -> last route it got
	asked  map[string][]string // node -> addresses it checked
}

func newExternalRig(t *testing.T) *externalRig {
	r := &externalRig{snapshotRig: newSnapshotRig(t), check: "{}", routes: map[string]string{}, asked: map[string][]string{}}
	ctx := context.Background()
	if _, err := r.orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "proj-b", Name: "B", Slug: "b", Environment: "production", Tags: "[]"}); err != nil {
		t.Fatal(err)
	}
	for _, node := range []string{"node-b", "node-c"} {
		if _, err := r.orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: node, Name: node, Status: "online"}); err != nil {
			t.Fatal(err)
		}
		tasks := make(chan *takov1.MasterTask, 10)
		sess := r.orch.RegisterAgentSession(node, tasks)
		t.Cleanup(func() { r.orch.UnregisterAgentSession(node) })
		go func() {
			for {
				select {
				case <-t.Context().Done(): // tasks stays open, a check may still send to it
					return
				case task := <-tasks:
					res := r.answer(node, task.GetContainerAction().GetAction())
					res.TaskId = task.GetTaskId()
					sess.HandleResult(res)
				}
			}
		}()
	}
	return r
}

func (r *externalRig) answer(node, action string) *takov1.AgentTaskResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refuse != "" && strings.HasPrefix(action, r.refuse) {
		return actionResult(false, "unsupported action: "+action)
	}
	if address, ok := strings.CutPrefix(action, "check-upstream:"); ok {
		r.asked[node] = append(r.asked[node], address)
		return actionResult(true, r.check)
	}
	if route, ok := strings.CutPrefix(action, "sync-routes:"); ok {
		r.routes[node] = route
	}
	return actionResult(true, "")
}

func (r *externalRig) set(check, refuse string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.check, r.refuse = check, refuse
}

func (r *externalRig) route(node string) (upstream string, domains []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var p struct {
		Upstream string   `json:"upstream"`
		Domains  []string `json:"domains"`
	}
	_ = json.Unmarshal([]byte(r.routes[node]), &p)
	return p.Upstream, p.Domains
}

const newPanel = `{"projectId":"proj-b","nodeId":"node-b","name":"Panel","type":"external","upstream":"https://panel.example.com","domains":["panel.test"]}`

func (r *externalRig) create() string {
	r.t.Helper()
	code, body := r.request(http.MethodPost, "/api/v1/services", newPanel)
	var srv struct{ ID, Status, Upstream, Warning string }
	if err := json.Unmarshal([]byte(body), &srv); err != nil || code != http.StatusCreated || srv.Status != "healthy" || srv.Upstream != "https://panel.example.com" || srv.Warning != "" {
		r.t.Fatalf("create = %d %s", code, body)
	}
	return srv.ID
}

func TestAnExternalServiceIsOnlyARoute(t *testing.T) {
	rig := newExternalRig(t)
	for name, c := range map[string]struct {
		check, refuse, body string
		code                int
		says                string
	}{
		"not an address":     {"{}", "", strings.Replace(newPanel, "https://panel.example.com", "http://tako-app-shop", 1), 400, "not a public name"},
		"refused by a node":  {`{"refused":"127.0.0.1 is the node itself"}`, "", newPanel, 400, "the node itself"},
		"an old agent":       {"{}", "check-upstream:", newPanel, 400, "too old"},
		"an unknown node":    {"{}", "", strings.Replace(newPanel, "node-b", "nowhere", 1), 400, "node not found"},
		"a broken answer":    {"what", "", newPanel, 502, "did not take"},
		"an unknown project": {"{}", "", strings.Replace(newPanel, "proj-b", "nothing", 1), 400, "project not found"},
	} {
		rig.set(c.check, c.refuse)
		if code, body := rig.request(http.MethodPost, "/api/v1/services", c.body); code != c.code || !strings.Contains(body, c.says) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if n := rig.text("SELECT COUNT(*) FROM services"); n != "0" {
		t.Fatalf("%s services were stored", n)
	}

	rig.set(`{"down":"It answers with 503"}`, "") // down is no reason to refuse it
	id := rig.create()
	if upstream, domains := rig.route("node-b"); upstream != "https://panel.example.com" || !slices.Contains(domains, "panel.test") {
		t.Errorf("route: %s %v", upstream, domains)
	}
	path := "/api/v1/services/" + id
	for _, get := range []string{path, "/api/v1/services"} {
		if code, body := rig.request(http.MethodGet, get, ""); code != 200 || !strings.Contains(body, `"upstream":"https://panel.example.com"`) {
			t.Errorf("%s = %d %s", get, code, body)
		}
	}

	for _, c := range [][3]string{
		{"POST", "/deploy", `{}`}, {"POST", "/exec", `{"command":"id"}`}, {"PUT", "/env", `[]`}, {"POST", "/image-check", ""},
		{"POST", "/crons", `{"name":"a","schedule":"* * * * *","command":"id"}`}, {"PUT", "/backup", `{}`}, {"POST", "/volume-backups/trigger", `{}`},
		{"PATCH", "", `{"action":"restart"}`}, {"PATCH", "", `{"status":"stopped"}`}, {"PATCH", "", `{"image":"nginx:1"}`}, {"PATCH", "", `{"nodeId":"node-c"}`},
		{"POST", "/move-node", `{"nodeId":"node-c"}`},
	} {
		if code, body := rig.request(c[0], path+c[1], c[2]); code != http.StatusConflict || !strings.Contains(body, "outside Tako") && !strings.Contains(body, "does not run") {
			t.Errorf("%v = %d %s", c, code, body)
		}
	}
	if s := rig.serviceState(id); s.Status != "healthy" || s.NodeID != "node-b" || s.Image != "" {
		t.Errorf("after the refused actions: %+v", s)
	}
	if n := rig.text("SELECT COUNT(*) FROM deployments"); n != "0" {
		t.Errorf("%s deployments", n)
	}
	// What is about the route still works.
	for _, body := range []string{`{"name":"Panel two"}`, `{"maintenanceMode":true}`, `{"maintenanceMode":false}`, `{"domains":[{"domain":"other.test"}]}`} {
		if code, answer := rig.request(http.MethodPatch, path, body); code != http.StatusOK || !strings.Contains(answer, `"upstream"`) {
			t.Errorf("%s = %d %s", body, code, answer)
		}
	}
	if upstream, domains := rig.route("node-b"); upstream != "https://panel.example.com" || !slices.Contains(domains, "other.test") || slices.Contains(domains, "panel.test") {
		t.Errorf("route after the change: %s %v", upstream, domains)
	}
}

func TestTheAddressOfAnExternalServiceChanges(t *testing.T) {
	rig := newExternalRig(t)
	id := rig.create()
	path := "/api/v1/services/" + id + "/upstream"
	stored := func(address, node string) {
		t.Helper()
		if got := rig.text("SELECT url FROM service_upstreams"); got != address {
			t.Errorf("stored %s, want %s", got, address)
		}
		if got := rig.serviceState(id).NodeID; got != node {
			t.Errorf("on %s, want %s", got, node)
		}
	}
	// Nothing changes when the node refuses the address or does not write the route.
	rig.set(`{"refused":"169.254.169.254 is for the metadata of a cloud"}`, "")
	if code, body := rig.request(http.MethodPut, path, `{"upstream":"http://meta.example.com"}`); code != 400 || !strings.Contains(body, "metadata") {
		t.Errorf("refused: %d %s", code, body)
	}
	rig.set("{}", "sync-routes:")
	if code, body := rig.request(http.MethodPut, path, `{"upstream":"http://10.0.0.5","nodeId":"node-c"}`); code != 502 {
		t.Errorf("no route: %d %s", code, body)
	}
	stored("https://panel.example.com", "node-b")

	rig.set("{}", "")
	if code, body := rig.request(http.MethodPut, path, `{"upstream":"http://10.0.0.5:8080","nodeId":"node-c"}`); code != 200 || !strings.Contains(body, `"warning":""`) {
		t.Fatalf("change: %d %s", code, body)
	}
	stored("http://10.0.0.5:8080", "node-c")
	if upstream, _ := rig.route("node-c"); upstream != "http://10.0.0.5:8080" {
		t.Errorf("the new node routes to %q", upstream)
	}
	if upstream, domains := rig.route("node-b"); upstream != "" || len(domains) != 0 {
		t.Errorf("the old node still routes %v to %q", domains, upstream)
	}
	rig.mu.Lock()
	if !slices.Contains(rig.asked["node-c"], "http://10.0.0.5:8080") {
		t.Errorf("the new node did not check it: %v", rig.asked)
	}
	rig.mu.Unlock()

	// A service of the same name is on the other node.
	rig.exec("INSERT INTO projects (id, name, slug) VALUES ('proj-c', 'C', 'c')")
	second := strings.NewReplacer("panel.test", "second.test", "proj-b", "proj-c").Replace(newPanel)
	if code, body := rig.request(http.MethodPost, "/api/v1/services", second); code != http.StatusCreated {
		t.Fatalf("second = %d %s", code, body)
	}
	if code, body := rig.request(http.MethodPut, path, `{"upstream":"http://10.0.0.5:8080","nodeId":"node-b"}`); code != http.StatusConflict {
		t.Errorf("a taken name: %d %s", code, body)
	}
	if node := rig.serviceState(id).NodeID; node != "node-c" {
		t.Errorf("moved to %s", node)
	}

	if _, err := rig.orch.DB().Exec("UPDATE services SET type = 'image' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	if code, _ := rig.request(http.MethodPut, path, `{"upstream":"http://10.0.0.5"}`); code != http.StatusConflict {
		t.Errorf("a service of Tako got an address: %d", code)
	}
}

// A route can open a private network, so members do not choose where one leads.
func TestOnlyAdminsConnectExternalServices(t *testing.T) {
	rig := newExternalRig(t)
	id := rig.create()
	member, err := rig.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: "mira", Name: "Mira", Email: "mira@example.com", PasswordHash: "x", Role: "member"})
	if err != nil {
		t.Fatal(err)
	}
	rig.orch.RegisterUserSession("member-session", member)
	for _, c := range [][3]string{
		{http.MethodPost, "/api/v1/services", strings.Replace(newPanel, "Panel", "Other", 1)},
		{http.MethodPut, "/api/v1/services/" + id + "/upstream", `{"upstream":"http://10.0.0.5"}`},
	} {
		req := httptest.NewRequest(c[0], c[1], strings.NewReader(c[2]))
		req.Header.Set("Authorization", "Bearer member-session")
		w := httptest.NewRecorder()
		rig.router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s = %d %s", c[0], w.Code, w.Body)
		}
	}
}

func TestExternalServicesAreChecked(t *testing.T) {
	rig := newExternalRig(t)
	id := rig.create()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rig.exec("UPDATE services SET status = 'unhealthy'") // its node was offline
	rig.orch.StartUpstreamChecks(ctx, 10*time.Millisecond)
	routed := func(want bool) func() bool {
		return func() bool { upstream, _ := rig.route("node-b"); return (upstream != "") == want }
	}
	eventually(t, "it recovers with its node", func() bool { return rig.serviceState(id).Status == "healthy" })
	rules := map[string]AlertRule{}
	for _, rule := range loadAlertRules(ctx, rig.orch) {
		rules[rule.ID] = rule
	}
	alert := func(bad bool, says string) func() bool {
		return func() bool {
			samples, _, err := collectAlertSamples(ctx, rig.orch, rules, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			return slices.ContainsFunc(samples, func(s alertSample) bool {
				return s.rule == ruleServiceDown && s.target == id && s.bad == bad && (!bad || strings.Contains(s.fired, says))
			})
		}
	}
	eventually(t, "no alert", alert(false, ""))
	rig.set(`{"down":"It answers with 503"}`, "")
	eventually(t, "an alert", alert(true, "It answers with 503"))

	// Its name points at the node itself now. A change of the route must not bring it back.
	rig.set(`{"refused":"127.0.0.1 is the node itself"}`, "")
	eventually(t, "the route is gone", routed(false))
	if err := rig.orch.SyncServiceRoutes(ctx, id); err != nil || !routed(false)() {
		t.Errorf("the route came back: %v", err)
	}
	rig.set("{}", "")
	eventually(t, "the route is back", routed(true))
}
