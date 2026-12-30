package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func TestComposeFromGitCreatedWithoutPathHasNoDockerfileField(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-cmp-1", Name: "master", Role: "leader", Status: "online"})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID: "proj-cmp-1", Name: "Compose Proj", Slug: "compose-proj", Environment: "production", Status: "healthy", Tags: "[]",
	})

	create := func(payload map[string]any) ServiceResponse {
		t.Helper()
		b, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(b)))
		if w.Code != http.StatusCreated {
			t.Fatalf("POST /api/v1/services failed (%d): %s", w.Code, w.Body.String())
		}
		var out ServiceResponse
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return out
	}
	get := func(id string) ServiceResponse {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+id, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET service failed (%d): %s", w.Code, w.Body.String())
		}
		var out ServiceResponse
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return out
	}

	compose := create(map[string]any{
		"projectId":   proj.ID,
		"nodeId":      "node-cmp-1",
		"name":        "Compose Git",
		"slug":        "compose-git",
		"type":        "compose",
		"repository":  "https://example.invalid/demo.git",
		"composeFile": "services:\n  web:\n    image: nginx:alpine\n",
	})
	if compose.Dockerfile != "" {
		t.Fatalf("new compose service reports dockerfile %q, want empty", compose.Dockerfile)
	}

	if _, err := dbConn.ExecContext(ctx, "UPDATE services SET dockerfile = 'Dockerfile' WHERE id = ?", compose.ID); err != nil {
		t.Fatal(err)
	}
	if got := get(compose.ID).Dockerfile; got != "" {
		t.Fatalf("legacy compose service reports dockerfile %q, want empty", got)
	}

	app := create(map[string]any{
		"projectId":  proj.ID,
		"nodeId":     "node-cmp-1",
		"name":       "Plain App",
		"slug":       "plain-app",
		"type":       "app",
		"repository": "https://example.invalid/app.git",
		"ports":      []int{3000},
	})
	if app.Dockerfile != "Dockerfile" {
		t.Fatalf("dockerfile service reports dockerfile %q, want Dockerfile", app.Dockerfile)
	}
}
