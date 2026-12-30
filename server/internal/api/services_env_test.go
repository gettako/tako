package api

import (
	"bytes"
	"context"
	"encoding/json"
	"gettako.dev/tako/internal/testutil"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestEnvUpdate_RedeployGatingAndHeader(t *testing.T) {
	dbConn, err := store.OpenDB(filepath.Join(t.TempDir(), "env-test.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(dbConn, bus, "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId:    "node-env-gate",
		Name:      "node-env-gate",
		IpAddress: "10.0.0.60",
	})
	taskChan := make(chan *takov1.MasterTask, 10)
	_ = orch.RegisterAgentSession("node-env-gate", taskChan)
	defer orch.UnregisterAgentSession("node-env-gate")

	putEnv := func(srvID string) *httptest.ResponseRecorder {
		body, _ := json.Marshal([]map[string]any{
			{"key": "APP_MODE", "value": "production", "isSecret": false},
		})
		req := httptest.NewRequest(http.MethodPut, "/api/v1/services/"+srvID+"/env", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("unhealthy service with active container triggers redeploy", func(t *testing.T) {
		srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
			ProjectID: "proj-env",
			NodeID:    "node-env-gate",
			Name:      "Unhealthy App",
			Slug:      "unhealthy-env-app",
			Type:      "app",
			Image:     "nginx:alpine",
		})
		if err != nil {
			t.Fatalf("CreateService failed: %v", err)
		}
		_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "unhealthy"})

		rec := putEnv(srv.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("X-Tako-Redeploy-Triggered"); got != "true" {
			t.Fatalf("expected X-Tako-Redeploy-Triggered=true for unhealthy service, got %q", got)
		}

		// Verify response body stays a plain JSON array
		var envResp []ServiceEnvVarResponse
		if err := json.NewDecoder(rec.Body).Decode(&envResp); err != nil || len(envResp) != 1 || envResp[0].Key != "APP_MODE" {
			t.Fatalf("expected JSON array with APP_MODE, err=%v resp=%+v", err, envResp)
		}

		deps, err := orch.Queries().ListDeploymentsByService(ctx, srv.ID)
		if err != nil || len(deps) == 0 {
			t.Fatalf("expected redeploy deployment to be created for unhealthy service, err=%v count=%d", err, len(deps))
		}
	})

	t.Run("stopped or never-deployed service skips redeploy cleanly", func(t *testing.T) {
		srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
			ProjectID: "proj-env",
			NodeID:    "node-env-gate",
			Name:      "Stopped App",
			Slug:      "stopped-env-app",
			Type:      "app",
			Image:     "nginx:alpine",
		})
		if err != nil {
			t.Fatalf("CreateService failed: %v", err)
		}
		// A created service is not deployed and has 0 deployments
		rec := putEnv(srv.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("X-Tako-Redeploy-Triggered"); got != "false" {
			t.Fatalf("expected X-Tako-Redeploy-Triggered=false for stopped service, got %q", got)
		}

		deps, err := orch.Queries().ListDeploymentsByService(ctx, srv.ID)
		if err != nil {
			t.Fatalf("ListDeploymentsByService failed: %v", err)
		}
		if len(deps) != 0 {
			t.Fatalf("expected 0 deployments for stopped service, got %d", len(deps))
		}
	})

	t.Run("maintenance service skips redeploy cleanly", func(t *testing.T) {
		srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
			ProjectID: "proj-env",
			NodeID:    "node-env-gate",
			Name:      "Maint Env App",
			Slug:      "maint-env-app",
			Type:      "app",
			Image:     "nginx:alpine",
		})
		if err != nil {
			t.Fatalf("CreateService failed: %v", err)
		}
		maint := true
		_, _ = orch.UpdateService(ctx, srv.ID, orchestrator.UpdateServiceParams{MaintenanceMode: &maint})
		_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "maintenance"})

		rec := putEnv(srv.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		if got := rec.Header().Get("X-Tako-Redeploy-Triggered"); got != "false" {
			t.Fatalf("expected X-Tako-Redeploy-Triggered=false in maintenance mode, got %q", got)
		}
	})
}
