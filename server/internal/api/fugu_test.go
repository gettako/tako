package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// Fugu came back after its removal when the browser did not wait for the end.
func TestARemovalOutlivesItsRequest(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO node_fugu (node_id) VALUES ('n1')`)
	tasks := make(chan *takov1.MasterTask, 4)
	session := rig.orch.RegisterAgentSession("n1", tasks)
	t.Cleanup(func() { rig.orch.UnregisterAgentSession("n1") })
	ctx, leave := context.WithCancel(t.Context())
	sent := make(chan string, 8)
	go func() {
		for task := range tasks {
			action := task.GetContainerAction()
			if action == nil {
				continue
			}
			leave()
			sent <- action.GetAction()
			if n, err := rig.orch.FuguNode(context.Background(), "n1"); err != nil || !n.Removing {
				t.Errorf("while it is removed: %+v %v", n, err)
			}
			session.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: `{"stale":[]}`},
			}})
		}
	}()
	req := httptest.NewRequest("DELETE", "/api/v1/nodes/n1/fugu", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"installed":false`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if len(sent) != 1 || !strings.Contains(<-sent, `"remove":true`) {
		t.Errorf("the node was asked %d more times", len(sent))
	}
	var audited int
	if err := rig.orch.DB().QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action = 'remove_fugu'`).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("audited %d times, %v", audited, err)
	}
}

func TestServiceFuguAPI(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES
		('s', 'p', 'n1', 'web', 'web', 'image', 'nginx:1', 'healthy'), ('db', 'p', 'n1', 'db', 'db', 'database', 'postgres:18', 'healthy')`)
	get := func() (f ServiceFugu) {
		t.Helper()
		rec := rig.request("GET", "/services/s/fugu", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &f); rec.Code != 200 || err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return f
	}
	if f := get(); f.Mode != "off" || f.Profile != "standard" || f.Allow == nil || f.Exclusions == nil || f.Node.Installed {
		t.Errorf("a new service = %+v", f)
	}
	if rec := rig.request("PUT", "/services/s/fugu", `{"mode":"block","profile":"strict","ban":"30m","allow":["192.0.2.1"],"exclusions":[{"path":"/a","rule":"native_rule:1"}]}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f := get(); f.Mode != "block" || f.Profile != "strict" || f.Ban != "30m" || f.Allow[0] != "192.0.2.1/32" || len(f.Exclusions) != 1 {
		t.Errorf("stored = %+v", f)
	}
	for body, code := range map[string]int{`{"mode":"blok","profile":"standard"}`: 400, `{`: 400} {
		if rec := rig.request("PUT", "/services/s/fugu", body); rec.Code != code {
			t.Errorf("%s = %d", body, rec.Code)
		}
	}
	if get().Mode != "block" {
		t.Error("a refused change was stored")
	}
	if rec := rig.request("PUT", "/services/db/fugu", `{"mode":"block","profile":"standard"}`); rec.Code != 400 {
		t.Errorf("a database = %d", rec.Code)
	}
	if rec := rig.request("GET", "/services/none/fugu", ""); rec.Code != 404 {
		t.Errorf("no service = %d", rec.Code)
	}

	rig.exec(`INSERT INTO fugu_events (id, service_id, at, action, client_ip, method, host, path, rules)
		VALUES ('x', 's', 1000, 'blocked', '192.0.2.1', 'GET', 'web.test', '/.env', '[{"name":"r","variables":["ARGS.id"]}]')`)
	if rec := rig.request("GET", "/services/s/fugu/events", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"variables":["ARGS.id"]`) {
		t.Errorf("events = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/services/s/fugu/events?before=1", ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("before the first = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/fugu", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"inUse":true`) {
		t.Errorf("with events = %d %s", rec.Code, rec.Body)
	}
	for query, want := range map[string]int{"": 1, "?service=s&result=blocked&search=env": 1, "?service=db": 0, "?result=passed": 0} {
		var list []map[string]any
		rec := rig.request("GET", "/fugu/events"+query, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &list); rec.Code != 200 || err != nil || len(list) != want {
			t.Errorf("%s = %d %s", query, rec.Code, rec.Body)
		}
	}
	if rec := rig.request("GET", "/fugu/events?grouped=true", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Errorf("grouped = %d %s", rec.Code, rec.Body)
	}
	rig.exec(`UPDATE fugu_events SET at = unixepoch('subsec') * 1000`)
	if rec := rig.request("GET", "/fugu/hours?days=7&service=s", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"stopped":1,"passed":0`) {
		t.Errorf("hours = %d %s", rec.Code, rec.Body)
	}
	for _, query := range []string{"days=0", "days=15", "days=x", "result=x"} {
		if rec := rig.request("GET", "/fugu/hours?"+query, ""); rec.Code != 400 {
			t.Errorf("hours of %s = %d", query, rec.Code)
		}
	}
	if rec := rig.request("GET", "/fugu/events?result=x", ""); rec.Code != 400 {
		t.Errorf("a wrong result = %d", rec.Code)
	}
	if rec := rig.request("GET", "/services/s/fugu/events?before=x", ""); rec.Code != 400 {
		t.Errorf("a wrong page = %d", rec.Code)
	}
}

func TestNodeFuguAPI(t *testing.T) {
	rig := newAlertRig(t)
	if rec := rig.request("GET", "/fugu", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"inUse":false`) {
		t.Errorf("nobody uses it = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/nodes", ""); rec.Code != 200 || strings.Contains(rec.Body.String(), `"fugu"`) {
		t.Errorf("a node without Fugu = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/nodes/n1/fugu", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"installed":false`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/nodes/n1/fugu/usage", ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("no usage yet = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/nodes/none/fugu/usage", ""); rec.Code != 404 {
		t.Errorf("the usage of no node = %d", rec.Code)
	}
	if rec := rig.request("POST", "/nodes/n1/fugu", ""); rec.Code != 409 {
		t.Errorf("an offline node = %d", rec.Code)
	}
	rig.exec(`UPDATE nodes SET ingress_status = 'disabled'`)
	if rec := rig.request("POST", "/nodes/n1/fugu", ""); rec.Code != 400 {
		t.Errorf("a node without Traefik = %d", rec.Code)
	}
	if rec := rig.request("DELETE", "/nodes/n1/fugu", ""); rec.Code != 502 {
		t.Errorf("removing from an offline node = %d", rec.Code)
	}
	if rec := rig.request("GET", "/nodes/none/fugu", ""); rec.Code != 404 {
		t.Errorf("no node = %d", rec.Code)
	}
}
