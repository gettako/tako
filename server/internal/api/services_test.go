package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"gettako.dev/tako/internal/testutil"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestServiceCRUDAndLifecycle(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()

	// 1. Prepare project & node
	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-test-crud",
		Name:        "CRUD Project",
		Slug:        "crud-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})

	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId: "node-srv-crud",
		Name:   "CRUD Node",
	})

	var serviceID string

	// 2. POST /api/v1/services - Create
	t.Run("Create Service", func(t *testing.T) {
		payload := api.CreateServiceRequest{
			ProjectID:       "prj-test-crud",
			NodeID:          "node-srv-crud",
			Name:            "Awesome Microservice",
			Slug:            "awesome-ms",
			Type:            "app",
			Repository:      "https://github.com/gettako/sample",
			Branch:          "main",
			Ports:           []int32{8080},
			Domains:         []string{"api.gettako.local"},
			EnvironmentVars: map[string]string{"PORT": "8080", "MODE": "test"},
		}
		data, _ := json.Marshal(payload)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
		}

		var res api.ServiceResponse
		if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}

		if res.Name != "Awesome Microservice" || res.Slug != "awesome-ms" {
			t.Fatalf("unexpected service fields: %+v", res)
		}
		if len(res.Domains) != 1 || res.Domains[0] != "api.gettako.local" {
			t.Fatalf("unexpected domains: %+v", res.Domains)
		}
		serviceID = res.ID
	})

	t.Run("Create Service with PublishToHost Default and Explicit", func(t *testing.T) {
		// When no domains provided, default PublishToHost should be true
		payload1 := api.CreateServiceRequest{
			ProjectID: "prj-test-crud",
			Name:      "Service No Domain",
			Image:     "nginx:alpine",
			Ports:     []int32{1337},
		}
		d1, _ := json.Marshal(payload1)
		req1 := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(d1))
		rec1 := httptest.NewRecorder()
		router.ServeHTTP(rec1, req1)
		if rec1.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec1.Code, rec1.Body.String())
		}
		var res1 api.ServiceResponse
		_ = json.NewDecoder(rec1.Body).Decode(&res1)
		if !res1.PublishToHost {
			t.Fatalf("expected PublishToHost to be true by default for service without domain")
		}

		// When explicitly false
		f := false
		payload2 := api.CreateServiceRequest{
			ProjectID:     "prj-test-crud",
			Name:          "Service Internal Only",
			Image:         "nginx:alpine",
			Ports:         []int32{3000},
			PublishToHost: &f,
		}
		d2, _ := json.Marshal(payload2)
		req2 := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(d2))
		rec2 := httptest.NewRecorder()
		router.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec2.Code, rec2.Body.String())
		}
		var res2 api.ServiceResponse
		_ = json.NewDecoder(rec2.Body).Decode(&res2)
		if res2.PublishToHost {
			t.Fatalf("expected PublishToHost to be false")
		}
	})

	// 3. GET /api/v1/services/{id} - Get single service
	t.Run("Get Service By ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+serviceID, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.ID != serviceID || res.Name != "Awesome Microservice" {
			t.Fatalf("unexpected service: %+v", res)
		}
		if len(res.EnvVars) != 2 {
			t.Fatalf("expected 2 env vars, got %d", len(res.EnvVars))
		}
	})

	// 4. GET /api/v1/services - List all
	t.Run("List Services", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}

		var res []api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if len(res) == 0 {
			t.Fatalf("expected at least 1 service")
		}
	})

	// 5. PATCH /api/v1/services/{id} - Update status (e.g. stopped)
	t.Run("Update Service Status", func(t *testing.T) {
		stored, err := orch.Queries().GetServiceByID(context.Background(), serviceID)
		if err != nil {
			t.Fatal(err)
		}
		connectAgent(t, orch, stored.NodeID)
		markDeployed(t, orch, serviceID)
		patchPayload := map[string]string{"status": "stopped"}
		data, _ := json.Marshal(patchPayload)

		req := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+serviceID, bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		// Verify changed status
		reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+serviceID, nil)
		recGet := httptest.NewRecorder()
		router.ServeHTTP(recGet, reqGet)

		var res api.ServiceResponse
		_ = json.NewDecoder(recGet.Body).Decode(&res)
		if res.Status != "stopped" {
			t.Fatalf("expected status stopped, got %s", res.Status)
		}
	})

	// 6. DELETE /api/v1/services/{id}
	t.Run("Delete Service", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/services/"+serviceID, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}

		// Verify deleted
		reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+serviceID, nil)
		recGet := httptest.NewRecorder()
		router.ServeHTTP(recGet, reqGet)
		if recGet.Code != http.StatusNotFound {
			t.Fatalf("expected 404 Not Found after delete, got %d", recGet.Code)
		}
	})
}

func TestServiceEnvironmentVariables(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()

	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-test-env",
		Name:        "Env Project",
		Slug:        "env-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})

	srv, _ := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "prj-test-env",
		NodeID:    "node-control",
		Name:      "Env App",
		Slug:      "env-app",
		Type:      "app",
	})

	// 1. Initial GET /api/v1/services/{id}/env
	t.Run("Get Initial Empty Env", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/env", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var res []api.ServiceEnvVarResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if len(res) != 0 {
			t.Fatalf("expected 0 env vars, got %d", len(res))
		}
	})

	// PUT body is a bare JSON array; the {envVars:[...]} object form is rejected.
	t.Run("Put Env Rejects Object Body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/services/"+srv.ID+"/env", bytes.NewReader([]byte(`{"envVars":[{"key":"A","value":"b"}]}`)))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for object body, got %d", rec.Code)
		}
	})

	// 2. PUT /api/v1/services/{id}/env - Add variables
	t.Run("Put Env Variables", func(t *testing.T) {
		payload := []map[string]any{
			{"key": "DB_HOST", "value": "postgres.local", "isSecret": false},
			{"key": "DB_PASS", "value": "supersecret", "isSecret": true},
			{"key": "", "value": "ignored", "isSecret": false}, // Empty key ignored
		}
		data, _ := json.Marshal(payload)

		req := httptest.NewRequest(http.MethodPut, "/api/v1/services/"+srv.ID+"/env", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}

		var res []api.ServiceEnvVarResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if len(res) != 2 {
			t.Fatalf("expected 2 valid env vars returned, got %d", len(res))
		}

		foundSecret := false
		for _, ev := range res {
			if ev.Key == "DB_PASS" && ev.IsSecret {
				foundSecret = true
			}
		}
		if !foundSecret {
			t.Fatalf("expected DB_PASS to be secret")
		}
	})

	// 3. GET /api/v1/services/{id}/env - Verify persisted
	t.Run("Verify Persisted Env", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/env", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var res []api.ServiceEnvVarResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if len(res) != 2 {
			t.Fatalf("expected 2 persisted env vars, got %d", len(res))
		}
	})
}

func TestServiceDeploymentsAndLogs(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()

	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-test-dep",
		Name:        "Dep Project",
		Slug:        "dep-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})

	srv, _ := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "prj-test-dep",
		NodeID:    "node-control",
		Name:      "Deploy App",
		Slug:      "deploy-app",
		Type:      "app",
	})

	var depID string

	// 1. POST /api/v1/services/{id}/deploy
	t.Run("Trigger Deployment", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/deploy", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusAccepted {
			t.Fatalf("expected 202 Accepted, got %d", rec.Code)
		}

		var res map[string]string
		_ = json.NewDecoder(rec.Body).Decode(&res)
		depID = res["deploymentId"]
		if depID == "" {
			t.Fatalf("expected non-empty deploymentId")
		}
	})

	// 2. GET /api/v1/deployments/{id}
	t.Run("Get Deployment", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/deployments/"+depID, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	// 3. GET /api/v1/services/{id}/deployments
	t.Run("List Service Deployments", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/deployments", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	// 4. GET /api/v1/deployments?serviceId=...
	t.Run("Filter Deployments By Query", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/deployments?serviceId="+srv.ID, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	// 4b. GET /api/v1/deployments (cluster-wide recent deployments)
	t.Run("List Recent Deployments Cluster Wide", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/deployments", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}

		var deps []map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &deps); err != nil {
			t.Fatalf("failed to decode deployments: %v", err)
		}
		if len(deps) == 0 {
			t.Fatalf("expected at least 1 recent deployment, got 0")
		}
		if deps[0]["service_name"] == "" {
			t.Errorf("expected service_name to be populated, got empty")
		}
	})

	// 5. GET /api/v1/deployments/{id}/logs (SSE)
	t.Run("Stream Deployment Logs SSE", func(t *testing.T) {
		time.Sleep(20 * time.Millisecond)
		// Populate initial logs in the deployment
		_ = orch.Queries().UpdateDeploymentStatus(ctx, db.UpdateDeploymentStatusParams{
			ID:     depID,
			Logs:   "[Build] Building container image...\n[Live] Service live\n",
			Status: "live",
			Steps:  "[]",
		})

		ctxTimeout, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()

		req := httptest.NewRequest(http.MethodGet, "/api/v1/deployments/"+depID+"/logs", nil).WithContext(ctxTimeout)
		rec := httptest.NewRecorder()

		// Serve in goroutine because SSE loop blocks until context cancelled
		doneCh := make(chan struct{})
		go func() {
			router.ServeHTTP(rec, req)
			close(doneCh)
		}()

		select {
		case <-doneCh:
		case <-time.After(1 * time.Second):
			t.Fatalf("SSE handler did not exit after context cancellation")
		}

		contentType := rec.Header().Get("Content-Type")
		if !strings.Contains(contentType, "text/event-stream") {
			t.Fatalf("expected text/event-stream header, got %s", contentType)
		}

		body := rec.Body.String()
		if !strings.Contains(body, "[Build] Building container image...") {
			t.Fatalf("expected body to contain initial logs, got: %s", body)
		}
	})

	// 6. GET /api/v1/deployments/{id}/logs/history
	t.Run("Get Deployment Logs History", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/deployments/"+depID+"/logs/history", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}

		historyLogs := rec.Body.String()
		if !strings.Contains(historyLogs, "[Build] Building container image...") {
			t.Fatalf("unexpected history response: %s", historyLogs)
		}
	})

	// 7. POST /api/v1/deployments/{id}/rollback
	t.Run("Rollback Deployment", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/"+depID+"/rollback", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusAccepted {
			t.Fatalf("expected 202 Accepted, got %d: %s", rec.Code, rec.Body.String())
		}

		var resp map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to parse JSON response: %v", err)
		}

		if resp["deploymentId"] == "" || resp["status"] != "queued" {
			t.Fatalf("unexpected rollback response: %v", resp)
		}
	})
}

func TestServiceExecAndLogsWithAgentSession(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()

	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-test-exec",
		Name:        "Exec Project",
		Slug:        "exec-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})

	if _, err := orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-worker-agent", Name: "node-worker-agent", Role: "worker", IpAddress: "10.0.0.9", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	srv, _ := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "prj-test-exec",
		NodeID:    "node-worker-agent",
		Name:      "Exec App",
		Slug:      "exec-app",
		Type:      "app",
	})

	// Create and register mock AgentSession
	taskChan := make(chan *takov1.MasterTask, 10)
	sess := orch.RegisterAgentSession("node-worker-agent", taskChan)
	defer orch.UnregisterAgentSession("node-worker-agent")

	// Mock agent task loop
	stopMock := make(chan struct{})
	defer close(stopMock)

	go func() {
		for {
			select {
			case <-stopMock:
				return
			case task := <-taskChan:
				if execReq := task.GetExec(); execReq != nil {
					sess.HandleResult(&takov1.AgentTaskResult{
						TaskId: task.TaskId,
						Result: &takov1.AgentTaskResult_ExecResult{
							ExecResult: &takov1.ExecCommandResponse{
								Output:   "root\n",
								ExitCode: 0,
							},
						},
					})
				} else if logsReq := task.GetContainerLogs(); logsReq != nil {
					sess.HandleResult(&takov1.AgentTaskResult{
						TaskId: task.TaskId,
						Result: &takov1.AgentTaskResult_ContainerLogsResult{
							ContainerLogsResult: &takov1.ContainerLogsResponse{
								Logs: "2026-10-07T06:00:00Z App is running successfully\n",
							},
						},
					})
				} else if actReq := task.GetContainerAction(); actReq != nil {
					sess.HandleResult(&takov1.AgentTaskResult{
						TaskId: task.TaskId,
						Result: &takov1.AgentTaskResult_ContainerActionResult{
							ContainerActionResult: &takov1.ContainerActionResponse{
								Success: true,
								Message: "Action executed",
							},
						},
					})
				}
			}
		}
	}()

	// 1. POST /api/v1/services/{id}/exec
	t.Run("Dispatch Exec Command to Agent", func(t *testing.T) {
		payload := map[string]string{"command": "whoami"}
		data, _ := json.Marshal(payload)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/exec", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}

		var res map[string]any
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res["output"] != "root\n" || res["exitCode"] != float64(0) {
			t.Fatalf("unexpected exec response: %+v", res)
		}
	})

	// 2. GET /api/v1/services/{id}/container-logs
	t.Run("Dispatch Container Logs to Agent", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/container-logs", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}

		var res map[string]string
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if !strings.Contains(res["logs"], "App is running successfully") {
			t.Fatalf("unexpected container logs response: %+v", res)
		}
	})

	// 3. PATCH /api/v1/services/{id} - Dispatches container action to Agent
	t.Run("Dispatch Container Action to Agent", func(t *testing.T) {
		markDeployed(t, orch, srv.ID)
		payload := map[string]string{"status": "stopped"}
		data, _ := json.Marshal(payload)

		req := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+srv.ID, bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}

func TestServiceValidationAndEdgeCases(t *testing.T) {
	router, _ := setupTestRouter(t)

	// 1. Create with invalid JSON
	t.Run("Invalid JSON Create Service", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services", strings.NewReader("invalid-json{"))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d", rec.Code)
		}
	})

	// 2. Non-existent service ID
	t.Run("Non-existent Service ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/non-existent-id", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 Not Found, got %d", rec.Code)
		}
	})

	// 3. Exec on non-existent service
	t.Run("Exec Non-existent Service", func(t *testing.T) {
		payload := map[string]string{"command": "ls"}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services/non-existent-id/exec", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 Not Found, got %d", rec.Code)
		}
	})

	// 4. Exec with empty command
	t.Run("Exec Empty Command", func(t *testing.T) {
		payload := map[string]string{"command": ""}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services/srv-dummy/exec", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 or 404, got %d", rec.Code)
		}
	})
}

func TestServiceDomainsAPI(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()

	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-dom-test",
		Name:        "Domain Project",
		Slug:        "domain-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "prj-dom-test",
		NodeID:    "node-control",
		Name:      "Domain App",
		Slug:      "domain-app",
		Type:      "app",
	})
	if err != nil {
		t.Fatalf("failed to create test service: %v", err)
	}

	var createdDomainID string

	// 1. POST /api/v1/services/{id}/domains - Add domain
	t.Run("Add Domain", func(t *testing.T) {
		payload := map[string]interface{}{
			"domain":  "myapp.example.com",
			"port":    3000,
			"path":    "/",
			"ssl":     true,
			"primary": true,
		}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
		}

		var dom api.ServiceDomainResponse
		_ = json.NewDecoder(rec.Body).Decode(&dom)
		if dom.Domain != "myapp.example.com" {
			t.Fatalf("expected myapp.example.com, got %s", dom.Domain)
		}
		if !dom.Primary {
			t.Fatalf("expected domain to be primary")
		}
		createdDomainID = dom.ID
	})

	// 2. GET /api/v1/services/{id}/domains - List domains
	t.Run("List Domains", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/domains", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}

		var list []api.ServiceDomainResponse
		_ = json.NewDecoder(rec.Body).Decode(&list)
		if len(list) != 1 {
			t.Fatalf("expected 1 domain, got %d", len(list))
		}
	})

	// 3. Add second domain and PATCH primary
	t.Run("Add Second and Set Primary", func(t *testing.T) {
		payload := map[string]interface{}{
			"domain": "second.example.com",
			"port":   8080,
		}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var secondDom api.ServiceDomainResponse
		_ = json.NewDecoder(rec.Body).Decode(&secondDom)

		// Set second as primary
		reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+srv.ID+"/domains/"+secondDom.ID+"/primary", nil)
		recPatch := httptest.NewRecorder()
		router.ServeHTTP(recPatch, reqPatch)
		if recPatch.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", recPatch.Code)
		}

		// Verify list
		reqList := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/domains", nil)
		recList := httptest.NewRecorder()
		router.ServeHTTP(recList, reqList)

		var updatedList []api.ServiceDomainResponse
		_ = json.NewDecoder(recList.Body).Decode(&updatedList)
		for _, d := range updatedList {
			if d.ID == secondDom.ID && !d.Primary {
				t.Fatalf("expected second domain to be primary")
			}
			if d.ID == createdDomainID && d.Primary {
				t.Fatalf("expected first domain to not be primary")
			}
		}

		// 4. DELETE /api/v1/services/{id}/domains/{domainId}
		reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/services/"+srv.ID+"/domains/"+createdDomainID, nil)
		recDel := httptest.NewRecorder()
		router.ServeHTTP(recDel, reqDel)
		if recDel.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", recDel.Code)
		}
	})
}

// markDeployed ends the state a created service starts in, as its first deployment would.
func markDeployed(t *testing.T, orch *orchestrator.Orchestrator, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := orch.Queries().UpdateServiceStatus(context.Background(), db.UpdateServiceStatusParams{ID: id, Status: "healthy"}); err != nil {
			t.Fatal(err)
		}
	}
}

// connectAgent gives a node an agent that does the container actions these tests ask for.
func connectAgent(t *testing.T, orch *orchestrator.Orchestrator, nodeID string) {
	t.Helper()
	tasks := make(chan *takov1.MasterTask, 8)
	sess := orch.RegisterAgentSession(nodeID, tasks)
	t.Cleanup(func() { orch.UnregisterAgentSession(nodeID); close(tasks) })
	go func() {
		for task := range tasks {
			name, _, _ := strings.Cut(task.GetContainerAction().GetAction(), ":")
			known := slices.Contains([]string{"start", "stop", "restart", "sync-routes", "update-limits"}, name)
			sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{Success: known, Message: "action " + name},
			}})
		}
	}()
}

func TestServiceActionsAndLimits(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()

	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-act-test",
		Name:        "Action Project",
		Slug:        "action-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "prj-act-test",
		NodeID:    "node-control",
		Name:      "Action App",
		Slug:      "action-app",
		Type:      "app",
	})
	if err != nil {
		t.Fatalf("failed to create test service: %v", err)
	}

	connectAgent(t, orch, srv.NodeID)
	markDeployed(t, orch, srv.ID)

	// 1. PATCH with action: stop
	t.Run("Stop Action", func(t *testing.T) {
		payload := map[string]string{"action": "stop"}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+srv.ID, bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.Status != "stopped" {
			t.Fatalf("expected status stopped, got %s", res.Status)
		}
	})

	// 2. PATCH with action: start
	t.Run("Start Action", func(t *testing.T) {
		payload := map[string]string{"action": "start"}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+srv.ID, bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.Status != "healthy" {
			t.Fatalf("expected status healthy, got %s", res.Status)
		}
	})

	// 3. PATCH with limits
	t.Run("Update Limits", func(t *testing.T) {
		payload := map[string]interface{}{
			"limits": map[string]interface{}{
				"cpuCores": 2.5,
				"memoryMb": 2048,
			},
		}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+srv.ID, bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.Limits.CPUCores != 2.5 || res.Limits.MemoryMB != 2048 {
			t.Fatalf("expected cpu 2.5 and mem 2048, got %+v", res.Limits)
		}
	})
}

func TestServiceMaintenanceMode(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()

	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-maint",
		Name:        "Maintenance Prj",
		Slug:        "maint-prj",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId: "node-maint",
		Name:   "Maint Node",
	})

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "prj-maint",
		NodeID:    "node-maint",
		Name:      "Maint App",
		Slug:      "maint-app",
		Type:      "app",
	})
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	t.Run("Default Maintenance Mode is False", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.MaintenanceMode {
			t.Fatalf("expected maintenanceMode to be false by default")
		}
	})

	markDeployed(t, orch, srv.ID)
	t.Run("1-Click Toggle Maintenance Mode ON", func(t *testing.T) {
		payload := map[string]interface{}{"enabled": true}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/maintenance", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if !res.MaintenanceMode {
			t.Fatalf("expected maintenanceMode to be true after toggle")
		}
	})

	t.Run("Verify Maintenance Mode is Persisted via GET", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if !res.MaintenanceMode {
			t.Fatalf("expected maintenanceMode to be true on GET")
		}
	})

	t.Run("Toggle Maintenance Mode OFF", func(t *testing.T) {
		payload := map[string]interface{}{"enabled": false}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/maintenance", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.MaintenanceMode {
			t.Fatalf("expected maintenanceMode to be false after disabling")
		}
	})
}

func TestServiceHealthCheckProbes(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()

	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "prj-probe",
		Name:        "Probe Prj",
		Slug:        "probe-prj",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId:    "node-probe",
		Name:      "Probe Node",
		IpAddress: "127.0.0.1",
	})

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "prj-probe",
		NodeID:    "node-probe",
		Name:      "Probe App",
		Slug:      "probe-app",
		Type:      "app",
	})
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	t.Run("Configure Health Check Probes via PATCH", func(t *testing.T) {
		payload := map[string]interface{}{
			"healthCheckPath":         "/healthz",
			"healthCheckPort":         8080,
			"healthCheckInterval":     10,
			"healthCheckTimeout":      4,
			"healthCheckRetries":      5,
			"healthCheckInitialDelay": 8,
		}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+srv.ID, bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d (body: %s)", rec.Code, rec.Body.String())
		}
		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.HealthCheckPath != "/healthz" {
			t.Errorf("expected healthCheckPath /healthz, got %s", res.HealthCheckPath)
		}
		if res.HealthCheckPort != 8080 {
			t.Errorf("expected healthCheckPort 8080, got %d", res.HealthCheckPort)
		}
		if res.HealthCheckInterval != 10 {
			t.Errorf("expected healthCheckInterval 10, got %d", res.HealthCheckInterval)
		}
		if res.HealthCheckTimeout != 4 {
			t.Errorf("expected healthCheckTimeout 4, got %d", res.HealthCheckTimeout)
		}
		if res.HealthCheckRetries != 5 {
			t.Errorf("expected healthCheckRetries 5, got %d", res.HealthCheckRetries)
		}
		if res.HealthCheckInitialDelay != 8 {
			t.Errorf("expected healthCheckInitialDelay 8, got %d", res.HealthCheckInitialDelay)
		}
	})

	t.Run("Verify Health Check Probes Persisted via GET", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		var res api.ServiceResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.HealthCheckPath != "/healthz" || res.HealthCheckInterval != 10 || res.HealthCheckRetries != 5 {
			t.Fatalf("health check probes not persisted properly: %+v", res)
		}
	})

	t.Run("Execute Health Check Test Probe via POST", func(t *testing.T) {
		// Spin up a real local HTTP server on 127.0.0.1 serving /healthz -> 200 and /broken -> 503
		probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/healthz" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("ok"))
				return
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer probeSrv.Close()

		_, portStr, err := net.SplitHostPort(strings.TrimPrefix(probeSrv.URL, "http://"))
		if err != nil {
			t.Fatalf("failed to parse probe server port: %v", err)
		}
		probePort, _ := strconv.Atoi(portStr)

		// 1. Reachable healthy target -> ok: true, status: 200
		okPayload, _ := json.Marshal(map[string]any{"path": "/healthz", "port": probePort})
		reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/health-check/test", bytes.NewReader(okPayload))
		reqOK.Header.Set("Content-Type", "application/json")
		recOK := httptest.NewRecorder()
		router.ServeHTTP(recOK, reqOK)
		if recOK.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for health-check/test, got %d (body: %s)", recOK.Code, recOK.Body.String())
		}
		var okRes struct {
			OK        bool   `json:"ok"`
			Status    int    `json:"status"`
			LatencyMS int64  `json:"latencyMs"`
			Message   string `json:"message"`
		}
		_ = json.NewDecoder(recOK.Body).Decode(&okRes)
		if !okRes.OK || okRes.Status != 200 {
			t.Fatalf("expected ok=true status=200 for healthy target, got %+v", okRes)
		}

		// 2. Reachable target returning 503 -> ok: false, status: 503
		failPayload, _ := json.Marshal(map[string]any{"path": "/broken", "port": probePort})
		reqFail := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/health-check/test", bytes.NewReader(failPayload))
		reqFail.Header.Set("Content-Type", "application/json")
		recFail := httptest.NewRecorder()
		router.ServeHTTP(recFail, reqFail)
		if recFail.Code != http.StatusOK {
			t.Fatalf("expected 200 OK envelope for failing probe, got %d", recFail.Code)
		}
		var failRes struct {
			OK     bool   `json:"ok"`
			Status int    `json:"status"`
			Error  string `json:"error"`
		}
		_ = json.NewDecoder(recFail.Body).Decode(&failRes)
		if failRes.OK || failRes.Status != 503 || failRes.Error == "" {
			t.Fatalf("expected ok=false status=503 for broken endpoint, got %+v", failRes)
		}

		// 3. Unreachable closed port -> ok: false, status: 0, non-empty error
		closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		_, closedPortStr, _ := net.SplitHostPort(strings.TrimPrefix(closedSrv.URL, "http://"))
		closedPort, _ := strconv.Atoi(closedPortStr)
		closedSrv.Close()

		unreachPayload, _ := json.Marshal(map[string]any{"path": "/healthz", "port": closedPort})
		reqUnreach := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/health-check/test", bytes.NewReader(unreachPayload))
		reqUnreach.Header.Set("Content-Type", "application/json")
		recUnreach := httptest.NewRecorder()
		router.ServeHTTP(recUnreach, reqUnreach)
		var unreachRes struct {
			OK     bool   `json:"ok"`
			Status int    `json:"status"`
			Error  string `json:"error"`
		}
		_ = json.NewDecoder(recUnreach.Body).Decode(&unreachRes)
		if unreachRes.OK || unreachRes.Status != 0 || unreachRes.Error == "" {
			t.Fatalf("expected ok=false status=0 for unreachable target, got %+v", unreachRes)
		}

		// 4. Invalid path with shell injection characters -> 400
		badPayload, _ := json.Marshal(map[string]any{"path": "/healthz; id", "port": probePort})
		reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/health-check/test", bytes.NewReader(badPayload))
		recBad := httptest.NewRecorder()
		router.ServeHTTP(recBad, reqBad)
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid probe path, got %d", recBad.Code)
		}

		// 5. Non-existent service should return 404
		reqNotFound := httptest.NewRequest(http.MethodPost, "/api/v1/services/non-existent-srv/health-check/test", bytes.NewReader(okPayload))
		recNotFound := httptest.NewRecorder()
		router.ServeHTTP(recNotFound, reqNotFound)
		if recNotFound.Code != http.StatusNotFound {
			t.Errorf("expected 404 for non-existent service, got %d", recNotFound.Code)
		}
	})
}
