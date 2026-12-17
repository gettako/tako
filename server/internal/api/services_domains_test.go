package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestDomainAddRemove_SyncsTraefikWithoutRedeploy(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := store.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(dbConn, bus, "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	_, _ = orch.RegisterNode(ctx, &takov1.RegisterNodeRequest{
		NodeId:      "node-dom-sync",
		Name:        "node-dom-sync",
		IpAddress:   "10.0.0.50",
		EnrollToken: "test-secret",
	})
	taskChan := make(chan *takov1.MasterTask, 10)
	sess := orch.RegisterAgentSession("node-dom-sync", taskChan)
	defer orch.UnregisterAgentSession("node-dom-sync")

	// Auto-acknowledge ContainerAction tasks on the mock agent
	doneAck := make(chan struct{})
	var receivedActions []string
	go func() {
		defer close(doneAck)
		for task := range taskChan {
			if task.GetDeploy() != nil {
				t.Errorf("domain add/remove must NOT dispatch a Deploy task, got: %+v", task.GetDeploy())
			}
			if ca := task.GetContainerAction(); ca != nil {
				receivedActions = append(receivedActions, ca.GetAction())
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					Result: &takov1.AgentTaskResult_ContainerActionResult{
						ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: "ok"},
					},
				})
			}
		}
	}()

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-dom-sync",
		NodeID:    "node-dom-sync",
		Name:      "Route Sync App",
		Slug:      "route-sync-app",
		Type:      "app",
		Image:     "nginx:alpine",
		Ports:     []int32{8080},
	})
	if err != nil {
		t.Fatalf("CreateService failed: %v", err)
	}
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "healthy"})

	// 1. Add custom domain via POST /api/v1/services/{id}/domains
	addBody, _ := json.Marshal(map[string]any{"domain": "app.sync.example.com", "port": 8080})
	reqAdd := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains", bytes.NewReader(addBody))
	recAdd := httptest.NewRecorder()
	router.ServeHTTP(recAdd, reqAdd)
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", recAdd.Code, recAdd.Body.String())
	}
	var addedDom ServiceDomainResponse
	_ = json.NewDecoder(recAdd.Body).Decode(&addedDom)

	// Verify 0 deployments were created
	depsAfterAdd, err := orch.Queries().ListDeploymentsByService(ctx, srv.ID)
	if err != nil {
		t.Fatalf("ListDeploymentsByService failed: %v", err)
	}
	if len(depsAfterAdd) != 0 {
		t.Fatalf("expected 0 deployments after adding domain, got %d", len(depsAfterAdd))
	}

	// 2. Delete custom domain via DELETE /api/v1/services/{id}/domains/{domainId}
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/services/"+srv.ID+"/domains/"+addedDom.ID, nil)
	recDel := httptest.NewRecorder()
	router.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on domain delete, got %d: %s", recDel.Code, recDel.Body.String())
	}

	// Verify still 0 deployments
	depsAfterDel, err := orch.Queries().ListDeploymentsByService(ctx, srv.ID)
	if err != nil {
		t.Fatalf("ListDeploymentsByService failed: %v", err)
	}
	if len(depsAfterDel) != 0 {
		t.Fatalf("expected 0 deployments after deleting domain, got %d", len(depsAfterDel))
	}

	close(taskChan)
	select {
	case <-doneAck:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for mock agent goroutine")
	}

	if len(receivedActions) != 2 {
		t.Fatalf("expected 2 sync-routes actions (add + remove), got %d: %v", len(receivedActions), receivedActions)
	}
	if !strings.HasPrefix(receivedActions[0], "sync-routes:") || !strings.Contains(receivedActions[0], "app.sync.example.com") {
		t.Fatalf("expected first sync-routes action to include new domain, got: %s", receivedActions[0])
	}
	if !strings.HasPrefix(receivedActions[1], "sync-routes:") || strings.Contains(receivedActions[1], "app.sync.example.com") {
		t.Fatalf("expected second sync-routes action to exclude removed domain, got: %s", receivedActions[1])
	}
}
