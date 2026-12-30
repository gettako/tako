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
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestServiceComposeFileValidationPersistenceAndDeployDispatch(t *testing.T) {
	tempDir := t.TempDir()
	database, err := store.OpenDB(filepath.Join(tempDir, "compose.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(database, bus, "test-secret")
	router := newTestRouter(t, database, orch)
	ctx := context.Background()

	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-cmp",
		Name:        "Compose Project",
		Slug:        "compose-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-cmp",
		Name:      "node-cmp",
		IpAddress: "127.0.0.1",
		Role:      "leader",
		Status:    "online",
	})

	// 1. Invalid composeFile YAML cases -> 400
	invalidComposes := []struct {
		name    string
		content string
	}{
		{"malformed yaml", "services:\n  web:\n    image: [unclosed"},
		{"missing services block", "version: '3.8'\nnetworks:\n  app:\n"},
		{"empty services map", "version: '3.8'\nservices: {}\n"},
	}

	for _, tc := range invalidComposes {
		t.Run("Invalid_"+tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{
				"projectId":   "prj-cmp",
				"nodeId":      "node-cmp",
				"name":        "Bad Compose",
				"slug":        "bad-compose",
				"type":        "app",
				"composeFile": tc.content,
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for %s, got %d: %s", tc.name, w.Code, w.Body.String())
			}
		})
	}

	// 2. Create service with valid composeFile
	composeYAML := "services:\n  web:\n    image: nginx:alpine\n    ports:\n      - \"8080:80\"\n"
	createBody, _ := json.Marshal(map[string]any{
		"projectId":   "prj-cmp",
		"nodeId":      "node-cmp",
		"name":        "My Stack",
		"slug":        "my-stack",
		"type":        "app",
		"composeFile": composeYAML,
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(createBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	wCreate := httptest.NewRecorder()
	router.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", wCreate.Code, wCreate.Body.String())
	}

	var created ServiceResponse
	_ = json.Unmarshal(wCreate.Body.Bytes(), &created)
	if created.ComposeFile != composeYAML {
		t.Fatalf("expected composeFile preserved on create, got %q", created.ComposeFile)
	}

	// 3. PATCH with invalid composeFile -> 400
	badPatch, _ := json.Marshal(map[string]any{"composeFile": "version: '3.8'\n"})
	reqBadPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+created.ID, bytes.NewReader(badPatch))
	reqBadPatch.Header.Set("Content-Type", "application/json")
	wBadPatch := httptest.NewRecorder()
	router.ServeHTTP(wBadPatch, reqBadPatch)
	if wBadPatch.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid PATCH composeFile, got %d: %s", wBadPatch.Code, wBadPatch.Body.String())
	}

	// 4. PATCH with updated valid composeFile -> 200 & persisted
	updatedYAML := "services:\n  web:\n    image: caddy:alpine\n"
	goodPatch, _ := json.Marshal(map[string]any{"composeFile": updatedYAML})
	reqGoodPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+created.ID, bytes.NewReader(goodPatch))
	reqGoodPatch.Header.Set("Content-Type", "application/json")
	wGoodPatch := httptest.NewRecorder()
	router.ServeHTTP(wGoodPatch, reqGoodPatch)
	if wGoodPatch.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for valid PATCH composeFile, got %d: %s", wGoodPatch.Code, wGoodPatch.Body.String())
	}
	var patched ServiceResponse
	_ = json.Unmarshal(wGoodPatch.Body.Bytes(), &patched)
	if patched.ComposeFile != updatedYAML {
		t.Fatalf("expected updated composeFile %q, got %q", updatedYAML, patched.ComposeFile)
	}

	// 5. GET /api/v1/services/{id} returns persisted composeFile
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+created.ID, nil)
	wGet := httptest.NewRecorder()
	router.ServeHTTP(wGet, reqGet)
	var fetched ServiceResponse
	_ = json.Unmarshal(wGet.Body.Bytes(), &fetched)
	if fetched.ComposeFile != updatedYAML {
		t.Fatalf("expected fetched composeFile %q, got %q", updatedYAML, fetched.ComposeFile)
	}

	// 6. TriggerDeploy sends _TAKO_COMPOSE_FILE to agent
	taskCh := make(chan *takov1.MasterTask, 4)
	sess := orch.RegisterAgentSession("node-cmp", taskCh)
	defer orch.UnregisterAgentSession("node-cmp")

	receivedCh := make(chan *takov1.DeployRequest, 1)
	go func() {
		select {
		case task := <-sess.TaskChan:
			if d := task.GetDeploy(); d != nil {
				receivedCh <- d
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: d.DeploymentId,
					Result: &takov1.AgentTaskResult_DeployLog{
						DeployLog: &takov1.DeployLogChunk{
							DeploymentId: d.DeploymentId,
							Step:         "Live",
							Message:      "ok",
						},
					},
				})
			}
		case <-time.After(3 * time.Second):
		}
	}()

	if _, err := orch.TriggerDeploy(ctx, created.ID); err != nil {
		t.Fatalf("TriggerDeploy failed: %v", err)
	}

	select {
	case deployReq := <-receivedCh:
		gotCompose := deployReq.GetEnvVars()["_TAKO_COMPOSE_FILE"]
		if !strings.Contains(gotCompose, "caddy:alpine") {
			t.Fatalf("expected _TAKO_COMPOSE_FILE in DeployRequest to contain updated compose YAML, got %q", gotCompose)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for DeployRequest")
	}
}
