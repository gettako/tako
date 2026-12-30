package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestDeploymentCancellationAndGlobalQueue(t *testing.T) {
	dbConn, err := store.OpenDB(filepath.Join(t.TempDir(), "cancel.db"))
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

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID: "node-cancel", Name: "worker-eu", Role: "leader", IpAddress: "10.0.0.10", PublicIp: "203.0.113.10", Status: "online",
	})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID: "proj-cancel", Name: "Core Platform", Slug: "core-platform", Environment: "production", Status: "healthy", Tags: "[]",
	})
	srv1, _ := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: proj.ID, NodeID: "node-cancel", Name: "Web API", Slug: "web-api", Type: "app", Image: "nginx:alpine", Ports: []int32{80},
	})
	srv2, _ := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: proj.ID, NodeID: "node-cancel", Name: "Worker", Slug: "worker", Type: "app", Image: "nginx:alpine", Ports: []int32{80},
	})

	// Seed a previously live deployment on srv1 and mark srv1 healthy
	liveDep, err := orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{
		ID: "dep-prev-live", ServiceID: srv1.ID, CommitHash: "aaaa1111", CommitMessage: "prev live",
		Branch: "main", Author: "sys", Status: "live", Steps: "[]", Logs: "ok\n", Url: "",
	})
	if err != nil {
		t.Fatalf("seed live dep failed: %v", err)
	}
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv1.ID, Status: "healthy"})

	// 1. Reject cancelling a terminal deployment with 409 Conflict
	wConflict := httptest.NewRecorder()
	router.ServeHTTP(wConflict, httptest.NewRequest(http.MethodPost, "/api/v1/deployments/"+liveDep.ID+"/cancel", nil))
	if wConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict cancelling live deployment, got %d: %s", wConflict.Code, wConflict.Body.String())
	}

	// 2. Reject cancelling non-existent deployment with 404 Not Found
	wNotFound := httptest.NewRecorder()
	router.ServeHTTP(wNotFound, httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-does-not-exist/cancel", nil))
	if wNotFound.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", wNotFound.Code)
	}

	// Register mock agent that holds running deploy open until cancel-deploy arrives
	taskCh := make(chan *takov1.MasterTask, 16)
	sess := orch.RegisterAgentSession("node-cancel", taskCh)
	defer orch.UnregisterAgentSession("node-cancel")

	var mu sync.Mutex
	var cancelActions []string
	var deployedIDs []string
	dep1Started := make(chan string, 1)

	go func() {
		for task := range taskCh {
			switch tsk := task.GetTask().(type) {
			case *takov1.MasterTask_Deploy:
				depID := tsk.Deploy.GetDeploymentId()
				mu.Lock()
				deployedIDs = append(deployedIDs, depID)
				mu.Unlock()
				// Report building step so deployment enters "building" status
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: depID,
					Result: &takov1.AgentTaskResult_DeployLog{
						DeployLog: &takov1.DeployLogChunk{
							DeploymentId: depID,
							Step:         "Build",
							Message:      "Building Docker image...",
						},
					},
				})
				select {
				case dep1Started <- depID:
				default:
				}
			case *takov1.MasterTask_ContainerAction:
				act := tsk.ContainerAction
				if act.GetAction() == "cancel-deploy" {
					mu.Lock()
					cancelActions = append(cancelActions, act.GetContainerId())
					mu.Unlock()
				}
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					Result: &takov1.AgentTaskResult_ContainerActionResult{
						ContainerActionResult: &takov1.ContainerActionResponse{
							Success: true,
							Message: "cancelled",
						},
					},
				})
			}
		}
	}()

	// Trigger deploy #1 on srv1 (runs & enters "building"), and deploy #2 on srv1 (queued behind #1!)
	dep1, err := orch.TriggerDeployWithParams(ctx, srv1.ID, "main", "bbbb2222")
	if err != nil {
		t.Fatalf("TriggerDeploy 1 failed: %v", err)
	}

	select {
	case <-dep1Started:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for dep1 to reach agent")
	}

	// Wait until DB shows dep1 status == "building"
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := orch.GetDeployment(ctx, dep1.ID)
		if cur.Status == "building" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	dep2, err := orch.TriggerDeployWithParams(ctx, srv1.ID, "main", "cccc3333")
	if err != nil {
		t.Fatalf("TriggerDeploy 2 failed: %v", err)
	}

	// Also insert a queued deployment on srv2 so GET /api/v1/deployments/queue spans multiple services
	dep3, err := orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{
		ID: "dep-srv2-queued", ServiceID: srv2.ID, CommitHash: "dddd4444", CommitMessage: "queued worker",
		Branch: "main", Author: "sys", Status: "queued", Steps: "[]", Logs: "", Url: "",
	})
	if err != nil {
		t.Fatalf("seed dep3 failed: %v", err)
	}

	// 3. GET /api/v1/deployments/queue must list running (dep1) first, then queued (dep2, dep3) with rich metadata
	wQueue := httptest.NewRecorder()
	router.ServeHTTP(wQueue, httptest.NewRequest(http.MethodGet, "/api/v1/deployments/queue", nil))
	if wQueue.Code != http.StatusOK {
		t.Fatalf("expected 200 for /deployments/queue, got %d: %s", wQueue.Code, wQueue.Body.String())
	}
	var queueResp []DeploymentResponse
	if err := json.Unmarshal(wQueue.Body.Bytes(), &queueResp); err != nil {
		t.Fatalf("decode queue failed: %v", err)
	}
	if len(queueResp) != 3 {
		t.Fatalf("expected 3 active deployments in queue, got %d: %+v", len(queueResp), queueResp)
	}
	if queueResp[0].ID != dep1.ID || queueResp[0].Status != "building" {
		t.Fatalf("expected building deployment %s first in queue, got %+v", dep1.ID, queueResp[0])
	}
	if queueResp[0].ServiceName != "Web API" || queueResp[0].ServiceSlug != "web-api" || queueResp[0].ProjectName != "Core Platform" || queueResp[0].NodeName != "worker-eu" {
		t.Fatalf("expected enriched service/project/node metadata in queue item, got %+v", queueResp[0])
	}

	// 4. GET /api/v1/deployments?status=queued&limit=5 filters by status
	wFiltered := httptest.NewRecorder()
	router.ServeHTTP(wFiltered, httptest.NewRequest(http.MethodGet, "/api/v1/deployments?status=queued&limit=5", nil))
	if wFiltered.Code != http.StatusOK {
		t.Fatalf("expected 200 for filtered deployments, got %d", wFiltered.Code)
	}
	var filtered []DeploymentResponse
	_ = json.Unmarshal(wFiltered.Body.Bytes(), &filtered)
	if len(filtered) != 2 {
		t.Fatalf("expected 2 queued deployments, got %d", len(filtered))
	}

	// 5. Cancel queued dep2 via service-scoped alias BEFORE dep1 finishes
	wCancel2 := httptest.NewRecorder()
	router.ServeHTTP(wCancel2, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv1.ID+"/deployments/"+dep2.ID+"/cancel", nil))
	if wCancel2.Code != http.StatusOK {
		t.Fatalf("expected 200 cancelling queued dep2, got %d: %s", wCancel2.Code, wCancel2.Body.String())
	}
	var cancel2Resp DeploymentResponse
	_ = json.Unmarshal(wCancel2.Body.Bytes(), &cancel2Resp)
	if cancel2Resp.Status != "cancelled" || cancel2Resp.FinishedAt == "" {
		t.Fatalf("expected cancelled dep2 with finishedAt, got %+v", cancel2Resp)
	}

	// 6. Cancel running dep1 via /api/v1/deployments/{id}/cancel
	wCancel1 := httptest.NewRecorder()
	router.ServeHTTP(wCancel1, httptest.NewRequest(http.MethodPost, "/api/v1/deployments/"+dep1.ID+"/cancel", nil))
	if wCancel1.Code != http.StatusOK {
		t.Fatalf("expected 200 cancelling running dep1, got %d: %s", wCancel1.Code, wCancel1.Body.String())
	}
	var cancel1Resp DeploymentResponse
	_ = json.Unmarshal(wCancel1.Body.Bytes(), &cancel1Resp)
	if cancel1Resp.Status != "cancelled" {
		t.Fatalf("expected cancelled dep1, got %+v", cancel1Resp)
	}

	// Allow queued goroutine for dep2 to wake up and skip cleanly
	time.Sleep(150 * time.Millisecond)

	// Verify agent received cancel-deploy for dep1 and NEVER received dep2!
	mu.Lock()
	gotCancels := append([]string(nil), cancelActions...)
	gotDeploys := append([]string(nil), deployedIDs...)
	mu.Unlock()
	if len(gotCancels) != 1 || gotCancels[0] != dep1.ID {
		t.Fatalf("expected agent cancel-deploy for %s, got %v", dep1.ID, gotCancels)
	}
	for _, id := range gotDeploys {
		if id == dep2.ID {
			t.Fatalf("cancelled queued deployment %s must never be dispatched to agent!", dep2.ID)
		}
	}

	// Verify dep1 stayed "cancelled" (never overwritten to "failed") and srv1 stayed "healthy" (prior live version intact)
	finalDep1, _ := orch.GetDeployment(ctx, dep1.ID)
	if finalDep1.Status != "cancelled" || !strings.Contains(finalDep1.Logs, "cancelled") {
		t.Fatalf("expected dep1 status=cancelled with cancellation log, got status=%s logs=%q", finalDep1.Status, finalDep1.Logs)
	}
	finalSrv1, _ := orch.Queries().GetServiceByID(ctx, srv1.ID)
	if finalSrv1.Status != "healthy" {
		t.Fatalf("expected srv1 to stay healthy after cancelling new deploy, got %s", finalSrv1.Status)
	}
	prevLiveCheck, _ := orch.GetDeployment(ctx, liveDep.ID)
	if prevLiveCheck.Status != "live" {
		t.Fatalf("expected previous live deployment to remain live, got %s", prevLiveCheck.Status)
	}

	// Queue should now contain only dep3
	wQueueAfter := httptest.NewRecorder()
	router.ServeHTTP(wQueueAfter, httptest.NewRequest(http.MethodGet, "/api/v1/deployments/queue", nil))
	var queueAfter []DeploymentResponse
	_ = json.Unmarshal(wQueueAfter.Body.Bytes(), &queueAfter)
	if len(queueAfter) != 1 || queueAfter[0].ID != dep3.ID {
		t.Fatalf("expected only %s left in queue, got %+v", dep3.ID, queueAfter)
	}
}
