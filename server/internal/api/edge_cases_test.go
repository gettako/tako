package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func TestAPI_EdgeCasesRollbackEnvAndRBAC(t *testing.T) {
	ctx := context.Background()
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "edge.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	router := newTestRouter(t, database, orch)

	// Seed node + project + service + deployments (superseded & failed)
	if _, err := orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-edge",
		Name:      "Edge Node",
		IpAddress: "127.0.0.1",
		Role:      "worker",
		Status:    "online",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-edge",
		Name:        "Edge Proj",
		Slug:        "edge-proj",
		Environment: "production",
		Tags:        "[]",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.Queries().CreateService(ctx, db.CreateServiceParams{
		ID:            "srv-edge",
		ProjectID:     "proj-edge",
		NodeID:        "node-edge",
		Name:          "Edge Svc",
		Slug:          "edge-svc",
		Type:          "app",
		Status:        "healthy",
		Image:         "nginx:alpine",
		Ports:         "[80]",
		Replicas:      1,
		CpuLimit:      1,
		MemoryLimitMb: 256,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{
		ID:            "dep-superseded",
		ServiceID:     "srv-edge",
		CommitHash:    "9c7028d",
		CommitMessage: "v1",
		Branch:        "main",
		Author:        "tester",
		Status:        "superseded",
		Steps:         "[]",
		Logs:          "",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{
		ID:            "dep-failed",
		ServiceID:     "srv-edge",
		CommitHash:    "bad0000",
		CommitMessage: "broken",
		Branch:        "main",
		Author:        "tester",
		Status:        "failed",
		Steps:         "[]",
		Logs:          "",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Rollback to missing deployment -> 404
	t.Run("rollback missing deployment returns 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-does-not-exist/rollback", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("got %d want 404 (%s)", w.Code, w.Body.String())
		}
	})

	// 2. Rollback to failed deployment -> 400
	t.Run("rollback failed deployment returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-failed/rollback", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d want 400 (%s)", w.Code, w.Body.String())
		}
	})

	// 3. Rollback to superseded deployment -> 202
	t.Run("rollback superseded deployment returns 202", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-superseded/rollback", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusAccepted {
			t.Fatalf("got %d want 202 (%s)", w.Code, w.Body.String())
		}
	})

	// 4. Invalid JSON payloads -> 400
	t.Run("invalid JSON payloads return 400", func(t *testing.T) {
		cases := []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/api/v1/projects", "{invalid"},
			{http.MethodPut, "/api/v1/services/srv-edge/env", `{"envVars":[{"key":"A","value":"1"}]}`},
			{http.MethodPut, "/api/v1/services/srv-edge/env", "not-json"},
			{http.MethodPost, "/api/v1/auth/login", "{bad"},
		}
		for _, tc := range cases {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest {
				t.Errorf("%s %s (%s): got %d want 400", tc.method, tc.path, tc.body, w.Code)
			}
		}
	})

	// 5. RBAC: non-admin member cannot create/delete users
	t.Run("non-admin member forbidden on admin user endpoints", func(t *testing.T) {
		member, err := orch.Queries().CreateUser(ctx, db.CreateUserParams{
			ID:           "usr_member_rbac",
			Email:        "member-rbac@gettako.dev",
			PasswordHash: "x",
			Name:         "Member",
			Role:         "member",
		})
		if err != nil {
			t.Fatal(err)
		}
		memberTok := "tako_tk_member_rbac"
		orch.RegisterUserSession(memberTok, member)

		body, _ := json.Marshal(map[string]string{
			"name":     "Blocked",
			"email":    "blocked@gettako.dev",
			"password": "Password123!",
			"role":     "member",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/users", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+memberTok)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("member POST /auth/users: got %d want 403", w.Code)
		}
	})
}
