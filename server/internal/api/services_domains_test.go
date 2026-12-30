package api

import (
	"bytes"
	"context"
	"encoding/json"
	"gettako.dev/tako/internal/testutil"
	"net/http"
	"net/http/httptest"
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

func TestDomainAddRemove_SyncsTraefikWithoutRedeploy(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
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
		NodeId:    "node-dom-sync",
		Name:      "node-dom-sync",
		IpAddress: "10.0.0.50",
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

func TestMaintenanceMode_StopsTrafficAndRestoresRealHealth(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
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
		NodeId:    "node-maint-sync",
		Name:      "node-maint-sync",
		IpAddress: "10.0.0.51",
	})
	taskChan := make(chan *takov1.MasterTask, 10)
	sess := orch.RegisterAgentSession("node-maint-sync", taskChan)
	defer orch.UnregisterAgentSession("node-maint-sync")

	doneAck := make(chan struct{})
	var actions []string
	go func() {
		defer close(doneAck)
		for task := range taskChan {
			if ca := task.GetContainerAction(); ca != nil {
				actions = append(actions, ca.GetAction())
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
		ProjectID: "proj-maint",
		NodeID:    "node-maint-sync",
		Name:      "Maint App",
		Slug:      "maint-live-app",
		Type:      "app",
		Image:     "nginx:alpine",
		Ports:     []int32{8080},
		Domains:   []string{"maint.example.com"},
	})
	if err != nil {
		t.Fatalf("CreateService failed: %v", err)
	}
	// Seed a live deployment and healthy status
	_, err = orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{
		ID:            "dep-live-maint-1",
		ServiceID:     srv.ID,
		CommitHash:    "abcd1234",
		CommitMessage: "live build",
		Branch:        "main",
		Author:        "system",
		Status:        "live",
		Steps:         "[]",
		Logs:          "",
	})
	if err != nil {
		t.Fatalf("CreateDeployment failed: %v", err)
	}
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "healthy"})

	// 1. Enable maintenance mode -> status becomes "maintenance" and sync-routes has maintenanceMode:true
	enBody, _ := json.Marshal(map[string]bool{"enabled": true})
	reqEn := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/maintenance", bytes.NewReader(enBody))
	recEn := httptest.NewRecorder()
	router.ServeHTTP(recEn, reqEn)
	if recEn.Code != http.StatusOK {
		t.Fatalf("expected 200 on enable maintenance, got %d: %s", recEn.Code, recEn.Body.String())
	}
	var enResp ServiceResponse
	_ = json.NewDecoder(recEn.Body).Decode(&enResp)
	if !enResp.MaintenanceMode || enResp.Status != "maintenance" {
		t.Fatalf("expected maintenanceMode=true and status=maintenance, got mode=%v status=%q", enResp.MaintenanceMode, enResp.Status)
	}

	// 2. Disable maintenance mode -> status restores to "healthy" (not stuck unhealthy/maintenance) and sync-routes restores normal routing
	disBody, _ := json.Marshal(map[string]bool{"enabled": false})
	reqDis := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/maintenance", bytes.NewReader(disBody))
	recDis := httptest.NewRecorder()
	router.ServeHTTP(recDis, reqDis)
	if recDis.Code != http.StatusOK {
		t.Fatalf("expected 200 on disable maintenance, got %d: %s", recDis.Code, recDis.Body.String())
	}
	var disResp ServiceResponse
	_ = json.NewDecoder(recDis.Body).Decode(&disResp)
	if disResp.MaintenanceMode || disResp.Status != "healthy" {
		t.Fatalf("expected maintenanceMode=false and status=healthy restored, got mode=%v status=%q", disResp.MaintenanceMode, disResp.Status)
	}

	close(taskChan)
	select {
	case <-doneAck:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for mock agent goroutine")
	}

	if len(actions) != 2 {
		t.Fatalf("expected 2 sync-routes actions, got %d: %v", len(actions), actions)
	}
	if !strings.Contains(actions[0], `"maintenanceMode":true`) {
		t.Fatalf("expected first route sync to enable maintenanceMode, got: %s", actions[0])
	}
	if strings.Contains(actions[1], `"maintenanceMode":true`) {
		t.Fatalf("expected second route sync to disable maintenanceMode, got: %s", actions[1])
	}
}

func TestDomainPathRouting_PersistsInternalPathAndSyncsPathRoute(t *testing.T) {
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

	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-path", Name: "node-path", IpAddress: "10.0.0.51"})
	taskChan := make(chan *takov1.MasterTask, 10)
	sess := orch.RegisterAgentSession("node-path", taskChan)
	defer orch.UnregisterAgentSession("node-path")

	actions := make(chan string, 10)
	go func() {
		for task := range taskChan {
			if ca := task.GetContainerAction(); ca != nil {
				actions <- ca.GetAction()
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					Result: &takov1.AgentTaskResult_ContainerActionResult{
						ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: "ok"},
					},
				})
			}
		}
	}()
	defer close(taskChan)

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-path", NodeID: "node-path", Name: "Path App", Slug: "path-app",
		Type: "app", Image: "nginx:alpine", Ports: []int32{8080},
	})
	if err != nil {
		t.Fatalf("CreateService failed: %v", err)
	}
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "healthy"})

	body, _ := json.Marshal(map[string]any{"domain": "api.path.example.com", "port": 8080, "path": "/api/", "internalPath": "/"})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains", bytes.NewReader(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/domains", nil))
	var list []ServiceDomainResponse
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list) != 1 || list[0].Path != "/api" || list[0].InternalPath != "/" {
		t.Fatalf("expected path=/api internalPath=/ after list round-trip, got %+v", list)
	}

	var payload struct {
		Domains    []string `json:"domains"`
		PathRoutes []struct {
			Domain, Path string
			InternalPath string `json:"internalPath"`
		} `json:"pathRoutes"`
	}
	select {
	case a := <-actions:
		if err := json.Unmarshal([]byte(strings.TrimPrefix(a, "sync-routes:")), &payload); err != nil {
			t.Fatalf("bad payload %q: %v", a, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no sync-routes action")
	}
	for _, d := range payload.Domains {
		if d == "api.path.example.com" {
			t.Fatalf("path-restricted domain must not be a host catch-all: %v", payload.Domains)
		}
	}
	if len(payload.PathRoutes) != 1 || payload.PathRoutes[0].Domain != "api.path.example.com" || payload.PathRoutes[0].Path != "/api" {
		t.Fatalf("expected one path route for /api, got %+v", payload.PathRoutes)
	}

	body, _ = json.Marshal(map[string]any{"domain": "bad.path.example.com", "path": "api"})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains", bytes.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for path without leading slash, got %d", rec.Code)
	}
}
