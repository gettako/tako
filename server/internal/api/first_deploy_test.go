package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #397: configure everything on the created service without the node hearing of it.
func TestUndeployedServiceIsConfiguredWithoutTouchingItsNode(t *testing.T) {
	rig := newSnapshotRig(t)
	id := rig.service("").ID
	var mu sync.Mutex
	var sent []string
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		// The placeholder page lists the node's domains; it is not the service's own route.
		if a := task.GetContainerAction().GetAction(); !strings.HasPrefix(a, "sync-placeholder") {
			mu.Lock()
			sent = append(sent, a)
			mu.Unlock()
		}
		return actionResult(true, "")
	})
	for _, q := range []string{
		"UPDATE services SET type = 'image', image = 'nginx:1', status = 'not_deployed'",
		"INSERT INTO nodes (id, name, ip_address, status, ingress_status) VALUES ('node-c', 'gamma', '10.0.0.9', 'online', 'active'), ('node-d', 'delta', '10.0.0.8', 'online', 'disabled')",
	} {
		if _, err := rig.orch.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/services/" + id
	patch := func(body string) (int, string) { return rig.request(http.MethodPatch, path, body) }

	for _, body := range []string{`{"action":"start"}`, `{"action":"stop"}`, `{"action":"restart"}`, `{"status":"healthy"}`, `{"maintenanceMode":true}`} {
		if code, answer := patch(body); code != http.StatusConflict || !strings.Contains(answer, "not been deployed yet") {
			t.Errorf("%s = %d %s", body, code, answer)
		}
	}
	if code, answer := rig.request(http.MethodPost, path+"/maintenance", `{"enabled":true}`); code != http.StatusConflict {
		t.Errorf("maintenance = %d %s", code, answer)
	}
	for _, body := range []string{`{"ports":[0]}`, `{"ports":[70000]}`} {
		if code, _ := patch(body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, code)
		}
	}

	code, answer := patch(`{"ports":[3000],"limits":{"cpuCores":1,"memoryMb":256},"envVars":[{"key":"A","value":"b"}],"domains":[{"domain":"fresh.example.com","port":3000}],"nodeId":"node-c"}`)
	if code != http.StatusOK {
		t.Fatalf("configure = %d %s", code, answer)
	}
	var got ServiceResponse
	if err := json.Unmarshal([]byte(answer), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "not_deployed" || got.NodeID != "node-c" || len(got.Ports) != 1 || got.Ports[0] != 3000 {
		t.Errorf("configured service = %+v", got)
	}
	if code, answer := patch(`{"nodeId":"node-d"}`); code != http.StatusConflict || !strings.Contains(answer, "no ingress") {
		t.Errorf("node without ingress for a service with a domain = %d %s", code, answer)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) > 0 {
		t.Errorf("the node was told %v", sent)
	}
	if s := rig.serviceState(id); s.Status != "not_deployed" || s.MaintenanceMode != 0 {
		t.Errorf("stored service = %s, maintenance %d", s.Status, s.MaintenanceMode)
	}
}

// #397: a service nobody deployed does not make its project look broken.
func TestProjectHealthIgnoresUndeployedServices(t *testing.T) {
	for _, tc := range []struct {
		total, healthy, notDeployed int
		want                        string
	}{{1, 0, 1, "healthy"}, {2, 1, 1, "healthy"}, {3, 1, 1, "degraded"}, {2, 0, 1, "unhealthy"}} {
		if got := mapProjectToResponse(db.Project{Status: "healthy"}, tc.total, tc.healthy, tc.notDeployed).Status; got != tc.want {
			t.Errorf("%+v = %s", tc, got)
		}
	}
}
