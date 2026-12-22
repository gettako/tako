package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestUpdatesAreRefusedWhileDeploying(t *testing.T) {
	router, orch, database := setupSystemTestRouter(t)
	defer database.Close()
	ctx := context.Background()

	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-busy", Name: "Busy", IpAddress: "10.0.0.20", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-idle", Name: "Idle", IpAddress: "10.0.0.21", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "proj-x", NodeID: "node-busy", Name: "Web", Slug: "web", Type: "app", Branch: "main", Ports: []int32{8080}})
	if err != nil {
		t.Fatal(err)
	}
	dep, err := orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{ID: "dep-busy", ServiceID: srv.ID, Status: "building", Steps: "[]"})
	if err != nil {
		t.Fatal(err)
	}

	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// The busy node is refused, naming the deployment.
	for _, path := range []string{"/api/v1/nodes/node-busy/traefik/upgrade", "/api/v1/system/ota"} {
		w := post(path, "")
		if w.Code != http.StatusConflict {
			t.Fatalf("%s: expected 409, got %d: %s", path, w.Code, w.Body.String())
		}
		var body struct {
			Code   string                          `json:"code"`
			Active []orchestrator.ActiveDeployment `json:"activeDeployments"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body.Code != "deployments_in_progress" || len(body.Active) != 1 || body.Active[0].ID != dep.ID {
			t.Fatalf("%s: unexpected body %s", path, w.Body.String())
		}
	}

	// A forced update goes through, and the ingress update of the whole cluster is refused like the rest.
	// (The node has no agent here, so it is still refused, but no longer for its deployment.)
	if w := post("/api/v1/nodes/node-busy/traefik/upgrade?force=true", ""); strings.Contains(w.Body.String(), "deployments_in_progress") {
		t.Fatalf("forced: got %d: %s", w.Code, w.Body.String())
	}
	if w := post("/api/v1/system/update", `{"target":"traefik"}`); w.Code != http.StatusConflict {
		t.Fatalf("system update: expected 409, got %d: %s", w.Code, w.Body.String())
	}
	if w := post("/api/v1/system/update", `{"target":"traefik","force":true}`); strings.Contains(w.Body.String(), "deployments_in_progress") {
		t.Fatalf("forced system update: got %d: %s", w.Code, w.Body.String())
	}

	// Finished, and leftover (older than the pipeline timeout) deployments do not block.
	_, _ = orch.DB().ExecContext(ctx, "UPDATE deployments SET status = 'live' WHERE id = ?", dep.ID)
	if w := post("/api/v1/nodes/node-busy/traefik/upgrade", ""); strings.Contains(w.Body.String(), "deployments_in_progress") {
		t.Fatalf("a finished deployment must not block: %s", w.Body.String())
	}
	_, _ = orch.DB().ExecContext(ctx, "UPDATE deployments SET status = 'building', created_at = datetime('now', '-30 minutes') WHERE id = ?", dep.ID)
	if w := post("/api/v1/nodes/node-busy/traefik/upgrade", ""); strings.Contains(w.Body.String(), "deployments_in_progress") {
		t.Fatalf("a stale deployment must not block: %s", w.Body.String())
	}
}
