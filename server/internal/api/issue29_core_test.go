package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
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

func TestIssue29_ServiceUsageListAndDetailNoFakeFallback(t *testing.T) {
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

	_, err = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-usage-1",
		Name:      "tako-master",
		Role:      "leader",
		IpAddress: "10.0.0.10",
		PublicIp:  "203.0.113.10",
		Status:    "online",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	proj, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-usage-1",
		Name:        "Usage Project",
		Slug:        "usage-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}

	srvWithData, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: proj.ID,
		NodeID:    "node-usage-1",
		Name:      "API Service",
		Slug:      "api-svc",
		Type:      "app",
		Image:     "nginx:alpine",
		Ports:     []int32{80},
	})
	if err != nil {
		t.Fatalf("CreateService 1 failed: %v", err)
	}
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srvWithData.ID, Status: "healthy"})

	srvNoData, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: proj.ID,
		NodeID:    "node-usage-1",
		Name:      "Idle Service",
		Slug:      "idle-svc",
		Type:      "app",
		Image:     "nginx:alpine",
		Ports:     []int32{80},
	})
	if err != nil {
		t.Fatalf("CreateService 2 failed: %v", err)
	}
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srvNoData.ID, Status: "healthy"})

	// Record telemetry using only container name "/tako-app-API-SVC-9c7028d1" (mixed case, no service_id)
	_, err = orch.Heartbeat(ctx, &takov1.HeartbeatRequest{
		NodeId:    "node-usage-1",
		Timestamp: time.Now().Unix(),
		Containers: []*takov1.ContainerTelemetry{
			{
				ContainerId:   "cid-1",
				Name:          "/tako-app-API-SVC-9c7028d1",
				CpuPercent:    18.5,
				MemoryUsedMb:  256,
				MemoryLimitMb: 1024,
				NetworkRxKbps: 12.4,
				NetworkTxKbps: 8.2,
			},
		},
	})
	if err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}

	// 1. GET /api/v1/services must include Usage on service cards!
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, httptest.NewRequest(http.MethodGet, "/api/v1/services", nil))
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET /api/v1/services, got %d: %s", wList.Code, wList.Body.String())
	}
	var list []ServiceResponse
	if err := json.Unmarshal(wList.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode services list failed: %v", err)
	}

	byID := map[string]ServiceResponse{}
	for _, s := range list {
		byID[s.ID] = s
	}
	gotWithData := byID[srvWithData.ID]
	if gotWithData.Usage == nil {
		t.Fatalf("expected non-nil usage in GET /api/v1/services for %s", srvWithData.ID)
	}
	if gotWithData.Usage.CPUPercent != 18.5 || gotWithData.Usage.MemoryUsedMB != 256 {
		t.Fatalf("unexpected usage in list: %+v", gotWithData.Usage)
	}
	if byID[srvNoData.ID].Usage != nil {
		t.Fatalf("expected nil usage for service with no telemetry, got %+v", byID[srvNoData.ID].Usage)
	}

	// 2. GET /api/v1/services/{id} must return real usage for srvWithData and NO fake 1.2% fallback for srvNoData
	wDetail1 := httptest.NewRecorder()
	router.ServeHTTP(wDetail1, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srvWithData.ID, nil))
	var detail1 ServiceResponse
	_ = json.Unmarshal(wDetail1.Body.Bytes(), &detail1)
	if detail1.Usage == nil || detail1.Usage.CPUPercent != 18.5 || detail1.Usage.MemoryUsedMB != 256 {
		t.Fatalf("expected real usage in GET /api/v1/services/{id}, got %+v", detail1.Usage)
	}

	wDetail2 := httptest.NewRecorder()
	router.ServeHTTP(wDetail2, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srvNoData.ID, nil))
	var detail2 ServiceResponse
	_ = json.Unmarshal(wDetail2.Body.Bytes(), &detail2)
	if detail2.Usage != nil {
		t.Fatalf("expected nil usage (no synthetic 1.2%% fallback) when no telemetry exists, got %+v", detail2.Usage)
	}
}

func TestIssue29_DomainVerifyNodePriorityAndRejectPrivateIPWhenClusterPublic(t *testing.T) {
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

	origLookup := lookupDomainIPs
	t.Cleanup(func() { lookupDomainIPs = origLookup })
	lookupDomainIPs = func(_ context.Context, host string) ([]net.IP, error) {
		switch host {
		case "private-only.example.com":
			return []net.IP{net.ParseIP("10.0.0.15")}, nil
		case "public.example.com":
			return []net.IP{net.ParseIP("203.0.113.55")}, nil
		default:
			return nil, nil
		}
	}

	// Offline leader with loopback IP + online worker with public IP
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-offline-leader",
		Name:      "old-leader",
		Role:      "leader",
		IpAddress: "127.0.0.1",
		PublicIp:  "",
		Status:    "offline",
	})
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-online-worker",
		Name:      "online-worker",
		Role:      "worker",
		IpAddress: "10.0.0.15",
		PublicIp:  "203.0.113.55",
		Status:    "online",
	})

	// 1. Expected IP should prefer the online node's public IP (NOT 127.0.0.1 from offline leader)
	bodyPub, _ := json.Marshal(map[string]any{"domain": "public.example.com"})
	wPub := httptest.NewRecorder()
	reqPub := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(bodyPub))
	reqPub.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wPub, reqPub)
	var respPub VerifyDomainResponse
	_ = json.Unmarshal(wPub.Body.Bytes(), &respPub)
	if respPub.ExpectedIP != "203.0.113.55" {
		t.Fatalf("expected ExpectedIP=203.0.113.55 (not 127.0.0.1), got %q", respPub.ExpectedIP)
	}
	if !respPub.DnsVerified {
		t.Fatalf("expected dnsVerified=true for public.example.com, got %+v", respPub)
	}

	// 2. Public domain resolving only to RFC1918 private IP while cluster has public IP must NOT be marked verified
	bodyPriv, _ := json.Marshal(map[string]any{"domain": "private-only.example.com", "expectedIp": "10.0.0.15"})
	wPriv := httptest.NewRecorder()
	reqPriv := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(bodyPriv))
	reqPriv.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wPriv, reqPriv)
	var respPriv VerifyDomainResponse
	_ = json.Unmarshal(wPriv.Body.Bytes(), &respPriv)
	if respPriv.DnsVerified {
		t.Fatalf("expected dnsVerified=false when public domain resolves only to RFC1918 IP while cluster has public IP, got %+v", respPriv)
	}

	// 3. sslip.io embedding private IP while cluster expects public IP must NOT be marked verified
	bodySslipPriv, _ := json.Marshal(map[string]any{"domain": "app-10-0-0-15.sslip.io"})
	wSslipPriv := httptest.NewRecorder()
	reqSslipPriv := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(bodySslipPriv))
	reqSslipPriv.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wSslipPriv, reqSslipPriv)
	var respSslipPriv VerifyDomainResponse
	_ = json.Unmarshal(wSslipPriv.Body.Bytes(), &respSslipPriv)
	if respSslipPriv.DnsVerified {
		t.Fatalf("expected dnsVerified=false for private sslip.io domain when cluster expects public IP, got %+v", respSslipPriv)
	}
}

func TestIssue29_ActivityFeedNewestFirstOrdering(t *testing.T) {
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

	// Insert audit logs with identical 1-second timestamp to verify deterministic newest-first tie-breaking
	sameTS := "2026-04-12 10:00:00"
	_, err = dbConn.ExecContext(ctx, `
		INSERT INTO audit_logs (id, actor_id, actor_name, actor_email, action, target_type, target_id, target_name, metadata, ip_address, timestamp) VALUES
		('aud-001', 'u1', 'Admin', 'a@b.c', 'first_action', 'service', 's1', 'S1', '{}', '127.0.0.1', ?),
		('aud-002', 'u1', 'Admin', 'a@b.c', 'second_action', 'service', 's1', 'S1', '{}', '127.0.0.1', ?),
		('aud-003', 'u1', 'Admin', 'a@b.c', 'third_action', 'service', 's1', 'S1', '{}', '127.0.0.1', ?)`,
		sameTS, sameTS, sameTS,
	)
	if err != nil {
		t.Fatalf("insert audit logs failed: %v", err)
	}

	wAudit := httptest.NewRecorder()
	router.ServeHTTP(wAudit, httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil))
	var logs []AuditLogResponse
	_ = json.Unmarshal(wAudit.Body.Bytes(), &logs)
	if len(logs) < 3 {
		t.Fatalf("expected at least 3 audit logs, got %d", len(logs))
	}
	if logs[0].ID != "aud-003" || logs[1].ID != "aud-002" || logs[2].ID != "aud-001" {
		t.Fatalf("expected newest-first order [aud-003 aud-002 aud-001], got [%s %s %s]", logs[0].ID, logs[1].ID, logs[2].ID)
	}

	// Same check for deployments with identical created_at second
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "n-ord", Name: "n", Role: "leader", Status: "online"})
	p, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "p-ord", Name: "P", Slug: "p-ord", Environment: "prod", Status: "healthy", Tags: "[]"})
	s, _ := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: p.ID, NodeID: "n-ord", Name: "S", Slug: "s-ord", Type: "app", Image: "nginx:alpine"})

	_, err = dbConn.ExecContext(ctx, `
		INSERT INTO deployments (id, service_id, commit_hash, commit_message, branch, author, status, url, steps, logs, duration_ms, started_at, created_at) VALUES
		('dep-001', ?, '1111111', 'm1', 'main', 'sys', 'superseded', '', '[]', '', 100, ?, ?),
		('dep-002', ?, '2222222', 'm2', 'main', 'sys', 'superseded', '', '[]', '', 100, ?, ?),
		('dep-003', ?, '3333333', 'm3', 'main', 'sys', 'live', '', '[]', '', 100, ?, ?)`,
		s.ID, sameTS, sameTS, s.ID, sameTS, sameTS, s.ID, sameTS, sameTS,
	)
	if err != nil {
		t.Fatalf("insert deployments failed: %v", err)
	}

	wDeps := httptest.NewRecorder()
	router.ServeHTTP(wDeps, httptest.NewRequest(http.MethodGet, "/api/v1/deployments", nil))
	var deps []DeploymentResponse
	_ = json.Unmarshal(wDeps.Body.Bytes(), &deps)
	if len(deps) < 3 {
		t.Fatalf("expected 3 deployments, got %d", len(deps))
	}
	if deps[0].ID != "dep-003" || deps[1].ID != "dep-002" || deps[2].ID != "dep-001" {
		t.Fatalf("expected newest-first deployments [dep-003 dep-002 dep-001], got [%s %s %s]", deps[0].ID, deps[1].ID, deps[2].ID)
	}
}

func TestIssue29_PipelineStagesPreserveDistinctTimestamps(t *testing.T) {
	dbConn, err := store.OpenDB(filepath.Join(t.TempDir(), "issue29_ts.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(dbConn, bus, "test-secret")
	ctx := context.Background()

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-ts", Name: "master", Role: "leader", IpAddress: "10.0.0.1", PublicIp: "203.0.113.1", Status: "online"})
	p, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "proj-ts", Name: "P", Slug: "proj-ts", Environment: "prod", Status: "healthy", Tags: "[]"})
	s, _ := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: p.ID, NodeID: "node-ts", Name: "App", Slug: "app-ts", Type: "app", Image: "nginx:alpine"})

	taskCh := make(chan *takov1.MasterTask, 4)
	sess := orch.RegisterAgentSession("node-ts", taskCh)
	defer orch.UnregisterAgentSession("node-ts")

	go func() {
		task := <-taskCh
		depReq := task.GetDeploy()
		if depReq == nil {
			return
		}
		send := func(step, msg string) {
			sess.HandleResult(&takov1.AgentTaskResult{
				TaskId: depReq.DeploymentId,
				Result: &takov1.AgentTaskResult_DeployLog{
					DeployLog: &takov1.DeployLogChunk{
						DeploymentId: depReq.DeploymentId,
						Step:         step,
						Message:      msg,
					},
				},
			})
		}
		time.Sleep(25 * time.Millisecond)
		send("Clone", "Cloning repo")
		time.Sleep(25 * time.Millisecond)
		send("Build", "Building image")
		time.Sleep(25 * time.Millisecond)
		send("Deploy", "Starting container")
		time.Sleep(25 * time.Millisecond)
		send("Live", "Deployment live")
	}()

	dep, err := orch.TriggerDeploy(ctx, s.ID)
	if err != nil {
		t.Fatalf("TriggerDeploy failed: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var finalDep db.Deployment
	for time.Now().Before(deadline) {
		finalDep, _ = orch.GetDeployment(ctx, dep.ID)
		if finalDep.Status == "live" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if finalDep.Status != "live" {
		t.Fatalf("expected live deployment, got %s", finalDep.Status)
	}

	var steps []orchestrator.DeploymentStepJSON
	if err := json.Unmarshal([]byte(finalDep.Steps), &steps); err != nil {
		t.Fatalf("unmarshal steps failed: %v", err)
	}
	if len(steps) < 5 {
		t.Fatalf("expected 5 stages (Queued, Clone, Build, Deploy, Live), got %d: %+v", len(steps), steps)
	}
	// Each stage must have its own distinct StartedAt (not all identical RFC3339 1-second strings)
	seenStarts := map[string]string{}
	for _, st := range steps {
		if st.StartedAt == "" || st.FinishedAt == "" {
			t.Fatalf("stage %s missing StartedAt/FinishedAt: %+v", st.Name, st)
		}
		if prev, dup := seenStarts[st.StartedAt]; dup {
			t.Fatalf("stage %s has identical StartedAt %q as stage %s (stages=%+v)", st.Name, st.StartedAt, prev, steps)
		}
		seenStarts[st.StartedAt] = st.Name
	}
}

func TestIssue29_NormalizeServiceTypeOnCreateAndExistingRows(t *testing.T) {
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

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-type-1", Name: "master", Role: "leader", Status: "online"})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID: "proj-type-1", Name: "Type Proj", Slug: "type-proj", Environment: "production", Status: "healthy", Tags: "[]",
	})

	createReq := func(payload map[string]any) ServiceResponse {
		t.Helper()
		b, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		if w.Code != http.StatusCreated {
			t.Fatalf("POST /api/v1/services failed (%d): %s", w.Code, w.Body.String())
		}
		var out ServiceResponse
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return out
	}

	// 1. type="app" + image + empty repository -> normalized to "image"
	imgSvc := createReq(map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-type-1",
		"name":      "Hello Tako",
		"slug":      "hello-tako",
		"type":      "app",
		"image":     "nginx:alpine",
		"ports":     []int{80},
	})
	if imgSvc.Type != "image" {
		t.Fatalf("expected type='image' for image-only service created with type='app', got %q", imgSvc.Type)
	}

	// 2. type="dockerfile" + image + empty repository -> normalized to "image"
	dockerImgSvc := createReq(map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-type-1",
		"name":      "Feat Volbackup",
		"slug":      "feat-volbackup",
		"type":      "dockerfile",
		"image":     "nginx:alpine",
		"ports":     []int{80},
	})
	if dockerImgSvc.Type != "image" {
		t.Fatalf("expected type='image' for image-only service created with type='dockerfile', got %q", dockerImgSvc.Type)
	}

	// 3. type="app" + composeFile -> normalized to "compose"
	composeSvc := createReq(map[string]any{
		"projectId":   proj.ID,
		"nodeId":      "node-type-1",
		"name":        "Compose Stack",
		"slug":        "compose-stack",
		"type":        "app",
		"composeFile": "services:\n  web:\n    image: nginx:alpine\n",
	})
	if composeSvc.Type != "compose" {
		t.Fatalf("expected type='compose' when composeFile is set, got %q", composeSvc.Type)
	}

	// 4. type="app" + git repository -> remains "app"
	gitSvc := createReq(map[string]any{
		"projectId":  proj.ID,
		"nodeId":     "node-type-1",
		"name":       "Git App",
		"slug":       "git-app",
		"type":       "app",
		"repository": "https://github.com/gettako/demo",
		"ports":      []int{3000},
	})
	if gitSvc.Type != "app" {
		t.Fatalf("expected type='app' for repository-backed service, got %q", gitSvc.Type)
	}

	// 5. Legacy DB row stored with type="app" + image="nginx:alpine" + repository=""
	if _, err := dbConn.ExecContext(ctx, "UPDATE services SET type = 'app' WHERE id = ?", imgSvc.ID); err != nil {
		t.Fatalf("force legacy DB type='app' failed: %v", err)
	}

	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, httptest.NewRequest(http.MethodGet, "/api/v1/services", nil))
	var list []ServiceResponse
	_ = json.Unmarshal(wList.Body.Bytes(), &list)
	foundInList := false
	for _, s := range list {
		if s.ID == imgSvc.ID {
			foundInList = true
			if s.Type != "image" {
				t.Fatalf("GET /api/v1/services: expected legacy image-only row normalized to 'image', got %q", s.Type)
			}
		}
	}
	if !foundInList {
		t.Fatalf("service %s not found in GET /api/v1/services", imgSvc.ID)
	}

	wDetail := httptest.NewRecorder()
	router.ServeHTTP(wDetail, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+imgSvc.ID, nil))
	var detail ServiceResponse
	_ = json.Unmarshal(wDetail.Body.Bytes(), &detail)
	if detail.Type != "image" {
		t.Fatalf("GET /api/v1/services/{id}: expected legacy image-only row normalized to 'image', got %q", detail.Type)
	}
}

func TestIssue29_HeartbeatPublishesContainersInNodeMetricsAndMatchesServiceEndpoints(t *testing.T) {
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

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-sse-1", Name: "master", Role: "leader", Status: "online"})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID: "proj-sse-1", Name: "SSE Proj", Slug: "sse-proj", Environment: "production", Status: "healthy", Tags: "[]",
	})
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: proj.ID,
		NodeID:    "node-sse-1",
		Name:      "Feat Volbackup",
		Slug:      "feat-volbackup",
		Type:      "app",
		Image:     "nginx:alpine",
		Ports:     []int32{80},
	})
	if err != nil {
		t.Fatalf("CreateService failed: %v", err)
	}
	// Keep status as "deploying" to verify active telemetry is not hidden while deploying
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "deploying"})

	sub := bus.Subscribe()
	defer bus.Unsubscribe(sub)

	_, err = orch.Heartbeat(ctx, &takov1.HeartbeatRequest{
		NodeId:        "node-sse-1",
		CpuPercent:    15.0,
		MemoryUsedMb:  1024,
		DiskUsedGb:    20,
		NetworkRxKbps: 10.5,
		NetworkTxKbps: 5.5,
		Timestamp:     time.Now().Unix(),
		Containers: []*takov1.ContainerTelemetry{
			{
				ContainerId:   "cid-vol-1",
				ServiceId:     srv.ID,
				Name:          "/tako-app-feat-volbackup-1a2b3c4d",
				CpuPercent:    12.5,
				MemoryUsedMb:  128,
				MemoryLimitMb: 512,
				NetworkRxKbps: 3.5,
				NetworkTxKbps: 1.5,
			},
		},
	})
	if err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}

	// 1. Verify EventNodeMetrics includes "containers" telemetry snapshot
	var metricsEv events.Event
	select {
	case metricsEv = <-sub:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for EventNodeMetrics")
	}
	if metricsEv.Type != events.EventNodeMetrics {
		t.Fatalf("expected event %s, got %s", events.EventNodeMetrics, metricsEv.Type)
	}
	rawPayload, _ := json.Marshal(metricsEv.Payload)
	var decoded struct {
		NodeID     string `json:"node_id"`
		Containers []struct {
			ServiceID     string  `json:"service_id"`
			ServiceSlug   string  `json:"service_slug"`
			Name          string  `json:"name"`
			CPUPercent    float64 `json:"cpu_percent"`
			MemoryUsedMB  int64   `json:"memory_used_mb"`
			MemoryLimitMB int64   `json:"memory_limit_mb"`
			NetworkRxKBps float64 `json:"network_rx_kbps"`
			NetworkTxKBps float64 `json:"network_tx_kbps"`
		} `json:"containers"`
	}
	if err := json.Unmarshal(rawPayload, &decoded); err != nil {
		t.Fatalf("decode EventNodeMetrics payload: %v", err)
	}
	if len(decoded.Containers) != 1 {
		t.Fatalf("expected 1 container in EventNodeMetrics payload, got %d (payload=%s)", len(decoded.Containers), string(rawPayload))
	}
	c := decoded.Containers[0]
	if c.ServiceID != srv.ID || c.ServiceSlug != "feat-volbackup" || c.MemoryUsedMB != 128 || c.CPUPercent != 12.5 {
		t.Fatalf("unexpected container telemetry in EventNodeMetrics: %+v", c)
	}

	// 2. Verify GET /api/v1/services, GET /api/v1/services/{id}, and GET /api/v1/services/{id}/metrics all agree on memoryUsedMb=128
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, httptest.NewRequest(http.MethodGet, "/api/v1/services", nil))
	var list []ServiceResponse
	_ = json.Unmarshal(wList.Body.Bytes(), &list)
	var listMem int64
	for _, s := range list {
		if s.ID == srv.ID {
			if s.Usage == nil {
				t.Fatalf("expected non-nil usage in GET /api/v1/services while deploying with active telemetry")
			}
			listMem = s.Usage.MemoryUsedMB
		}
	}

	wDetail := httptest.NewRecorder()
	router.ServeHTTP(wDetail, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID, nil))
	var detail ServiceResponse
	_ = json.Unmarshal(wDetail.Body.Bytes(), &detail)
	if detail.Usage == nil {
		t.Fatalf("expected non-nil usage in GET /api/v1/services/{id}")
	}

	wMetrics := httptest.NewRecorder()
	router.ServeHTTP(wMetrics, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/metrics?range=15m", nil))
	var metricPts []struct {
		Memory int64 `json:"memory"`
	}
	_ = json.Unmarshal(wMetrics.Body.Bytes(), &metricPts)
	if len(metricPts) == 0 {
		t.Fatalf("expected metric points from GET /api/v1/services/{id}/metrics")
	}
	latestMetricsMem := metricPts[len(metricPts)-1].Memory

	if listMem != 128 || detail.Usage.MemoryUsedMB != 128 || latestMetricsMem != 128 {
		t.Fatalf("telemetry mismatch across endpoints: list=%d detail=%d metrics=%d (want 128)", listMem, detail.Usage.MemoryUsedMB, latestMetricsMem)
	}
}
