package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestServiceReplicasValidationPersistenceAndDeployDispatch(t *testing.T) {
	tempDir := t.TempDir()
	database, err := store.OpenDB(filepath.Join(tempDir, "replicas.db"))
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
		ID:          "prj-rep",
		Name:        "Replicas Project",
		Slug:        "replicas-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-rep",
		Name:      "node-rep",
		IpAddress: "127.0.0.1",
		Role:      "leader",
		Status:    "online",
	})

	// 1. Create with out-of-range replicas -> 400
	for _, badRep := range []int{0, -2, 21, 25} {
		body, _ := json.Marshal(map[string]any{
			"projectId": "prj-rep",
			"nodeId":    "node-rep",
			"name":      "Bad Rep",
			"slug":      "bad-rep",
			"type":      "app",
			"image":     "nginx:alpine",
			"ports":     []int{80},
			"replicas":  badRep,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for create replicas=%d, got %d: %s", badRep, w.Code, w.Body.String())
		}
	}

	// 2. Create with replicas=3 -> 201 and persisted
	createBody, _ := json.Marshal(map[string]any{
		"projectId": "prj-rep",
		"nodeId":    "node-rep",
		"name":      "Scaled Web",
		"slug":      "scaled-web",
		"type":      "app",
		"image":     "nginx:alpine",
		"ports":     []int{80},
		"replicas":  3,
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
	if created.Replicas != 3 {
		t.Fatalf("expected created replicas=3, got %d", created.Replicas)
	}

	// 3. PATCH with invalid replicas -> 400
	for _, badRep := range []int{0, 25} {
		patchBody, _ := json.Marshal(map[string]any{"replicas": badRep})
		reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+created.ID, bytes.NewReader(patchBody))
		reqPatch.Header.Set("Content-Type", "application/json")
		wPatch := httptest.NewRecorder()
		router.ServeHTTP(wPatch, reqPatch)
		if wPatch.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for PATCH replicas=%d, got %d: %s", badRep, wPatch.Code, wPatch.Body.String())
		}
	}

	// 4. TriggerDeploy sends _TAKO_REPLICAS="3" to agent
	taskCh := make(chan *takov1.MasterTask, 4)
	sess := orch.RegisterAgentSession("node-rep", taskCh)
	defer orch.UnregisterAgentSession("node-rep")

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
		if got := deployReq.GetEnvVars()["_TAKO_REPLICAS"]; got != "3" {
			t.Fatalf("expected _TAKO_REPLICAS=3 in DeployRequest, got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for DeployRequest")
	}
}
