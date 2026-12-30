package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestTraefikPeerAddressIsSeparateFromVisitor(t *testing.T) {
	line := `{"ClientAddr":"[::ffff:198.51.100.10]:5678","ClientHost":"192.0.2.12","RequestHost":"app.example.com","RequestMethod":"GET","RequestPath":"/"}`
	entry, ok := parseTraefikLogEntry(line, db.Node{})
	if !ok || entry.ClientIP != "192.0.2.12" || entry.PeerIP != "198.51.100.10" {
		t.Fatalf("visitor = %q, peer = %q, parsed = %t", entry.ClientIP, entry.PeerIP, ok)
	}
}

func TestGlobalIngressAccessLogsAPI(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "access.log")
	sampleLine := `{"StartUTC":"2026-06-07T10:00:01Z","ClientHost":"127.0.0.1","RequestMethod":"GET","RequestPath":"/api/v1/health","RequestProtocol":"HTTP/1.1","DownstreamStatus":200,"Duration":1200000,"RequestHost":"api-service.gettako.cloud","RouterName":"api-service-secure@file","ServiceName":"api-service"}` + "\n"
	if err := os.WriteFile(logPath, []byte(sampleLine), 0o644); err != nil {
		t.Fatalf("failed to write sample access log: %v", err)
	}
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", logPath)

	database, err := store.OpenDB(":memory:")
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

	// 1. Setup test node
	nodeID := "node-ingress-test"
	_, err = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        nodeID,
		Name:      "test-ingress-node",
		IpAddress: "192.168.1.100",
		Status:    "online",
	})
	if err != nil {
		t.Fatalf("failed to create test node: %v", err)
	}

	// 2. Setup test project and service
	proj, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-ingress-test",
		Name:        "Ingress Test Project",
		Slug:        "ingress-test-project",
		Environment: "production",
	})
	if err != nil {
		t.Fatalf("failed to create test project: %v", err)
	}

	srv, err := orch.Queries().CreateService(ctx, db.CreateServiceParams{
		ID:        "srv-ingress-test",
		ProjectID: proj.ID,
		NodeID:    nodeID,
		Name:      "API Service",
		Slug:      "api-service",
		Status:    "healthy",
		Ports:     "[8080]",
	})
	if err != nil {
		t.Fatalf("failed to create test service: %v", err)
	}

	// 3. Test GET /api/v1/ingress/access-logs (Global)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ingress/access-logs", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for global ingress access logs, got %d: %s", w.Code, w.Body.String())
	}

	var logs []TraefikAccessLogEntry
	if err := json.Unmarshal(w.Body.Bytes(), &logs); err != nil {
		t.Fatalf("failed to parse access logs JSON: %v", err)
	}
	if len(logs) == 0 {
		t.Fatalf("expected non-empty ingress access logs, got 0")
	}

	// Verify entries have NodeID, NodeName, and Host
	first := logs[0]
	if first.NodeID == "" || first.NodeName == "" {
		t.Errorf("expected nodeID and nodeName populated, got nodeID=%q, nodeName=%q", first.NodeID, first.NodeName)
	}
	if first.Host == "" {
		t.Errorf("expected host populated, got empty host")
	}

	// 4. Test filtering by status: GET /api/v1/ingress/access-logs?status=2xx
	reqStatus := httptest.NewRequest(http.MethodGet, "/api/v1/ingress/access-logs?status=2xx", nil)
	wStatus := httptest.NewRecorder()
	router.ServeHTTP(wStatus, reqStatus)

	if wStatus.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for status filter, got %d", wStatus.Code)
	}
	var statusLogs []TraefikAccessLogEntry
	_ = json.Unmarshal(wStatus.Body.Bytes(), &statusLogs)
	for _, entry := range statusLogs {
		if entry.StatusCode < 200 || entry.StatusCode >= 300 {
			t.Errorf("expected 2xx status, got %d", entry.StatusCode)
		}
	}

	// 5. Test filtering by node: GET /api/v1/ingress/access-logs?nodeId=node-ingress-test
	reqNode := httptest.NewRequest(http.MethodGet, "/api/v1/ingress/access-logs?nodeId="+nodeID, nil)
	wNode := httptest.NewRecorder()
	router.ServeHTTP(wNode, reqNode)

	if wNode.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for nodeId filter, got %d", wNode.Code)
	}
	var nodeLogs []TraefikAccessLogEntry
	_ = json.Unmarshal(wNode.Body.Bytes(), &nodeLogs)
	if len(nodeLogs) == 0 {
		t.Fatalf("expected logs for node %s, got 0", nodeID)
	}
	for _, entry := range nodeLogs {
		if entry.NodeID != nodeID {
			t.Errorf("expected nodeId %q, got %q", nodeID, entry.NodeID)
		}
	}

	// 6. Test filtering by service: GET /api/v1/ingress/access-logs?serviceId=srv-ingress-test
	reqSrv := httptest.NewRequest(http.MethodGet, "/api/v1/ingress/access-logs?serviceId="+srv.ID, nil)
	wSrv := httptest.NewRecorder()
	router.ServeHTTP(wSrv, reqSrv)

	if wSrv.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for serviceId filter, got %d", wSrv.Code)
	}
	var srvLogs []TraefikAccessLogEntry
	_ = json.Unmarshal(wSrv.Body.Bytes(), &srvLogs)
	for _, entry := range srvLogs {
		if entry.ServiceName != srv.Slug {
			t.Errorf("expected serviceName %q, got %q", srv.Slug, entry.ServiceName)
		}
	}

	// 7. Test alias route: GET /api/v1/traefik/access-logs
	reqAlias := httptest.NewRequest(http.MethodGet, "/api/v1/traefik/access-logs?limit=10", nil)
	wAlias := httptest.NewRecorder()
	router.ServeHTTP(wAlias, reqAlias)

	if wAlias.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for /traefik/access-logs alias, got %d", wAlias.Code)
	}
}

func TestServiceAccessLogsFromTraefikJSONFile(t *testing.T) {
	tempDir := t.TempDir()
	logPath := filepath.Join(tempDir, "access.log")
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", logPath)

	database, err := store.OpenDB(filepath.Join(tempDir, "logs.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	router := newTestRouter(t, database, orch)
	ctx := context.Background()

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-edge-1",
		Name:      "edge-01",
		IpAddress: "10.0.0.10",
		Status:    "online",
	})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-logs",
		Name:        "Logs Project",
		Slug:        "logs-project",
		Environment: "production",
	})
	srv, _ := orch.Queries().CreateService(ctx, db.CreateServiceParams{
		ID:        "srv-web-api",
		ProjectID: proj.ID,
		NodeID:    "node-edge-1",
		Name:      "Web API",
		Slug:      "web-api",
		Status:    "healthy",
		Ports:     "[8080]",
	})
	otherSrv, _ := orch.Queries().CreateService(ctx, db.CreateServiceParams{
		ID:        "srv-quiet",
		ProjectID: proj.ID,
		NodeID:    "node-edge-1",
		Name:      "Quiet Service",
		Slug:      "quiet-svc",
		Status:    "healthy",
		Ports:     "[8080]",
	})
	_, _ = orch.Queries().CreateServiceDomain(ctx, db.CreateServiceDomainParams{
		ID:        "dom-1",
		ServiceID: srv.ID,
		Domain:    "app.example.com",
	})

	// 1. When access log file does not exist yet, return [] (never null)
	reqMissing := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/access-logs", nil)
	wMissing := httptest.NewRecorder()
	router.ServeHTTP(wMissing, reqMissing)
	if wMissing.Code != http.StatusOK {
		t.Fatalf("expected 200 OK when access log missing, got %d: %s", wMissing.Code, wMissing.Body.String())
	}
	if strings.TrimSpace(wMissing.Body.String()) != "[]" {
		t.Fatalf("expected JSON empty array [] when access log missing, got: %s", wMissing.Body.String())
	}

	// 2. Write real Traefik JSON access log lines (matching domain, matching router, and unrelated service)
	sampleLines := strings.Join([]string{
		`{"StartUTC":"2026-06-07T10:00:01Z","ClientHost":"203.0.113.5","RequestMethod":"GET","RequestPath":"/health","RequestProtocol":"HTTP/2.0","DownstreamStatus":200,"Duration":2500000,"RequestHost":"app.example.com","RouterName":"custom-domain@file","ServiceName":"backend@file"}`,
		`{"StartUTC":"2026-06-07T10:00:02Z","ClientHost":"203.0.113.6","RequestMethod":"POST","RequestPath":"/api/orders","RequestProtocol":"HTTP/2.0","DownstreamStatus":201,"Duration":15000000,"RequestHost":"internal.example.com","RouterName":"tako-app-web-api-https@file","ServiceName":"tako-app-web-api@file"}`,
		`{"StartUTC":"2026-06-07T10:00:03Z","ClientHost":"198.51.100.9","RequestMethod":"GET","RequestPath":"/unrelated","RequestProtocol":"HTTP/1.1","DownstreamStatus":404,"Duration":500000,"RequestHost":"other.example.com","RouterName":"tako-app-billing-https@file","ServiceName":"tako-app-billing@file"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(logPath, []byte(sampleLines), 0o644); err != nil {
		t.Fatalf("failed to write sample access log: %v", err)
	}

	reqLogs := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/access-logs", nil)
	wLogs := httptest.NewRecorder()
	router.ServeHTTP(wLogs, reqLogs)
	if wLogs.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", wLogs.Code, wLogs.Body.String())
	}

	var entries []TraefikAccessLogEntry
	if err := json.Unmarshal(wLogs.Body.Bytes(), &entries); err != nil {
		t.Fatalf("failed to decode entries: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 matching access log entries (domain + router), got %d: %+v", len(entries), entries)
	}
	// Latest-first ordering: POST /api/orders then GET /health
	if entries[0].Method != "POST" || entries[0].Path != "/api/orders" || entries[0].StatusCode != 201 || entries[0].DurationMs != 15 {
		t.Errorf("unexpected first entry: %+v", entries[0])
	}
	if entries[1].Method != "GET" || entries[1].Path != "/health" || entries[1].StatusCode != 200 || entries[1].ClientIP != "203.0.113.5" || entries[1].Host != "app.example.com" {
		t.Errorf("unexpected second entry: %+v", entries[1])
	}

	// 3. Service with no matching entries returns [] (never null)
	reqQuiet := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+otherSrv.ID+"/access-logs", nil)
	wQuiet := httptest.NewRecorder()
	router.ServeHTTP(wQuiet, reqQuiet)
	if wQuiet.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for quiet service, got %d", wQuiet.Code)
	}
	if strings.TrimSpace(wQuiet.Body.String()) != "[]" {
		t.Fatalf("expected JSON empty array [] for quiet service, got: %s", wQuiet.Body.String())
	}
}

func TestParseTraefikLogEntry_DockerTimestampsAndNonAccessLogs(t *testing.T) {
	node := db.Node{ID: "node-1", Name: "master-01"}

	// 1. Plain JSON access log
	plain := `{"StartUTC":"2026-12-17T03:00:01Z","ClientHost":"203.0.113.10","RequestMethod":"GET","RequestPath":"/hello","RequestProtocol":"HTTP/2.0","DownstreamStatus":200,"Duration":3400000,"RequestHost":"demo.example.com","RouterName":"demo-app-secure@file","ServiceName":"demo-app@file"}`
	entry, ok := parseTraefikLogEntry(plain, node)
	if !ok {
		t.Fatalf("expected plain JSON access log to parse")
	}
	if entry.Method != "GET" || entry.Path != "/hello" || entry.StatusCode != 200 || entry.DurationMs != 3.4 || entry.Host != "demo.example.com" {
		t.Errorf("unexpected parsed entry: %+v", entry)
	}

	// 2. Docker timestamp prefixed JSON access log
	prefixed := `2026-12-17T03:00:02.987654321Z {"StartUTC":"2026-12-17T03:00:02Z","ClientHost":"198.51.100.22","RequestMethod":"POST","RequestPath":"/submit","RequestProtocol":"HTTP/1.1","DownstreamStatus":201,"Duration":8500000,"RequestHost":"demo-10-0-0-1.sslip.io","RouterName":"demo-app-preview@file","ServiceName":"demo-app@file"}`
	entry2, ok := parseTraefikLogEntry(prefixed, node)
	if !ok {
		t.Fatalf("expected Docker-timestamp-prefixed JSON access log to parse")
	}
	if entry2.Method != "POST" || entry2.Path != "/submit" || entry2.StatusCode != 201 || entry2.RouterName != "demo-app-preview@file" {
		t.Errorf("unexpected prefixed parsed entry: %+v", entry2)
	}

	// 3. Traefik startup/info JSON log MUST be rejected (not turned into fake GET / 200)
	startupJSON := `2026-12-17T03:00:00.000000000Z {"level":"info","time":"2026-12-17T03:00:00Z","message":"Configuration loaded from file: /etc/traefik/traefik.yml"}`
	if bad, ok := parseTraefikLogEntry(startupJSON, node); ok {
		t.Fatalf("expected startup JSON log to be rejected, but parsed: %+v", bad)
	}

	// 4. Plain non-JSON Traefik log MUST be rejected
	plainNoise := `2026-12-17T03:00:00Z time="2026-12-17T03:00:00Z" level=info msg="Starting Traefik"`
	if bad, ok := parseTraefikLogEntry(plainNoise, node); ok {
		t.Fatalf("expected non-JSON log line to be rejected, but parsed: %+v", bad)
	}
}

func TestMatchesServiceAccessLog_DynamicRoutersAndDomains(t *testing.T) {
	tests := []struct {
		name    string
		entry   TraefikAccessLogEntry
		slugs   []string
		domains []string
		want    bool
	}{
		{
			name:  "matches dynamic preview router",
			entry: TraefikAccessLogEntry{RouterName: "fastapi-service-preview@file", ServiceName: "fastapi-service@file"},
			slugs: []string{"fastapi-service"},
			want:  true,
		},
		{
			name:  "matches dynamic secure router",
			entry: TraefikAccessLogEntry{RouterName: "fastapi-service-secure@file", ServiceName: "fastapi-service@file"},
			slugs: []string{"fastapi-service"},
			want:  true,
		},
		{
			name:  "matches commit preview router",
			entry: TraefikAccessLogEntry{RouterName: "fastapi-service-86436999-preview@file", ServiceName: "fastapi-service-86436999@file"},
			slugs: []string{"fastapi-service"},
			want:  true,
		},
		{
			name:    "matches custom host domain with port",
			entry:   TraefikAccessLogEntry{RouterName: "custom@file", ServiceName: "other@file", Host: "api.example.com:443"},
			slugs:   []string{"my-app"},
			domains: []string{"api.example.com"},
			want:    true,
		},
		{
			name:  "does not cross-match substring of another service",
			entry: TraefikAccessLogEntry{RouterName: "billing-api-secure@file", ServiceName: "billing-api@file", Host: "billing-api.example.com"},
			slugs: []string{"api"},
			want:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := matchesServiceAccessLog(tc.entry, tc.slugs, tc.domains)
			if got != tc.want {
				t.Errorf("matchesServiceAccessLog(%+v, %v, %v) = %v, want %v", tc.entry, tc.slugs, tc.domains, got, tc.want)
			}
		})
	}
}

func TestServiceAccessLogs_FetchesFromAgentTraefikContainerOnMasterAndWorker(t *testing.T) {
	tempDir := t.TempDir()
	// Point local file path to a non-existent file so endpoint MUST fetch live logs from tako-traefik via agent
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", filepath.Join(tempDir, "missing.log"))

	database, err := store.OpenDB(filepath.Join(tempDir, "agent-logs.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	router := newTestRouter(t, database, orch)
	ctx := context.Background()

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-master-logs",
		Name:      "tako-master-01",
		IpAddress: "10.0.0.10",
		Role:      "leader",
		Status:    "online",
	})
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-worker-logs",
		Name:      "tako-worker-01",
		IpAddress: "10.0.0.11",
		Role:      "worker",
		Status:    "online",
	})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-agent-logs",
		Name:        "Agent Logs Project",
		Slug:        "agent-logs-project",
		Environment: "production",
	})
	masterSrv, _ := orch.Queries().CreateService(ctx, db.CreateServiceParams{
		ID:        "srv-master-app",
		ProjectID: proj.ID,
		NodeID:    "node-master-logs",
		Name:      "Master App",
		Slug:      "master-app",
		Status:    "healthy",
		Ports:     "[8000]",
	})
	workerSrv, _ := orch.Queries().CreateService(ctx, db.CreateServiceParams{
		ID:        "srv-worker-app",
		ProjectID: proj.ID,
		NodeID:    "node-worker-logs",
		Name:      "Worker App",
		Slug:      "worker-app",
		Status:    "healthy",
		Ports:     "[8000]",
	})

	startMockAgent := func(nodeID, logPayload string) func() {
		ch := make(chan *takov1.MasterTask, 4)
		sess := orch.RegisterAgentSession(nodeID, ch)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for task := range ch {
				if req := task.GetContainerLogs(); req != nil {
					if req.GetContainerId() == "tako-traefik" {
						sess.HandleResult(&takov1.AgentTaskResult{
							TaskId: task.GetTaskId(),
							NodeId: nodeID,
							Result: &takov1.AgentTaskResult_ContainerLogsResult{
								ContainerLogsResult: &takov1.ContainerLogsResponse{
									Logs: logPayload,
								},
							},
						})
					}
				}
			}
		}()
		return func() {
			orch.UnregisterAgentSession(nodeID)
			close(ch)
			<-done
		}
	}

	masterTraefikOutput := strings.Join([]string{
		`2026-12-17T03:10:00.000000000Z {"level":"info","time":"2026-12-17T03:10:00Z","message":"Configuration loaded from file: /etc/traefik/traefik.yml"}`,
		`2026-12-17T03:10:01.100000000Z {"StartUTC":"2026-12-17T03:10:01Z","ClientHost":"203.0.113.1","RequestMethod":"GET","RequestPath":"/ping","RequestProtocol":"HTTP/1.1","DownstreamStatus":200,"Duration":4200000,"RequestHost":"master-app-10-0-0-10.sslip.io","RouterName":"master-app-preview@file","ServiceName":"master-app@file"}`,
		`2026-12-17T03:10:02.200000000Z {"StartUTC":"2026-12-17T03:10:02Z","ClientHost":"203.0.113.2","RequestMethod":"GET","RequestPath":"/other","RequestProtocol":"HTTP/1.1","DownstreamStatus":200,"Duration":1100000,"RequestHost":"other.example.com","RouterName":"unrelated-secure@file","ServiceName":"unrelated@file"}`,
	}, "\n") + "\n"
	cleanupMaster := startMockAgent("node-master-logs", masterTraefikOutput)
	defer cleanupMaster()

	workerTraefikOutput := strings.Join([]string{
		`2026-12-17T03:11:00.000000000Z {"level":"info","time":"2026-12-17T03:11:00Z","message":"Starting Traefik"}`,
		`2026-12-17T03:11:05.500000000Z {"StartUTC":"2026-12-17T03:11:05Z","ClientHost":"198.51.100.77","RequestMethod":"POST","RequestPath":"/v1/items","RequestProtocol":"HTTP/2.0","DownstreamStatus":201,"Duration":9500000,"RequestHost":"worker-app.example.com","RouterName":"worker-app-secure@file","ServiceName":"worker-app@file"}`,
	}, "\n") + "\n"
	cleanupWorker := startMockAgent("node-worker-logs", workerTraefikOutput)
	defer cleanupWorker()

	// 1. Master service receives filtered Traefik logs from master agent container logs
	reqMaster := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+masterSrv.ID+"/access-logs", nil)
	wMaster := httptest.NewRecorder()
	router.ServeHTTP(wMaster, reqMaster)
	if wMaster.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for master service access logs, got %d: %s", wMaster.Code, wMaster.Body.String())
	}
	var masterEntries []TraefikAccessLogEntry
	if err := json.Unmarshal(wMaster.Body.Bytes(), &masterEntries); err != nil {
		t.Fatalf("decode master entries failed: %v", err)
	}
	if len(masterEntries) != 1 || masterEntries[0].Path != "/ping" || masterEntries[0].StatusCode != 200 {
		t.Fatalf("expected 1 matching master entry (/ping 200), got: %+v", masterEntries)
	}

	// 2. Worker service receives filtered Traefik logs from worker agent container logs
	reqWorker := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+workerSrv.ID+"/access-logs", nil)
	wWorker := httptest.NewRecorder()
	router.ServeHTTP(wWorker, reqWorker)
	if wWorker.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for worker service access logs, got %d: %s", wWorker.Code, wWorker.Body.String())
	}
	var workerEntries []TraefikAccessLogEntry
	if err := json.Unmarshal(wWorker.Body.Bytes(), &workerEntries); err != nil {
		t.Fatalf("decode worker entries failed: %v", err)
	}
	if len(workerEntries) != 1 || workerEntries[0].Method != "POST" || workerEntries[0].Path != "/v1/items" || workerEntries[0].StatusCode != 201 {
		t.Fatalf("expected 1 matching worker entry (POST /v1/items 201), got: %+v", workerEntries)
	}

	// 3. Node access logs on worker node returns worker's logs without startup noise
	reqNode := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-worker-logs/traefik/access-logs", nil)
	wNode := httptest.NewRecorder()
	router.ServeHTTP(wNode, reqNode)
	if wNode.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for worker node access logs, got %d", wNode.Code)
	}
	var nodeEntries []TraefikAccessLogEntry
	_ = json.Unmarshal(wNode.Body.Bytes(), &nodeEntries)
	if len(nodeEntries) != 1 || nodeEntries[0].Path != "/v1/items" {
		t.Fatalf("expected 1 access log on worker node, got: %+v", nodeEntries)
	}
}

func TestEnsureTraefikAccessLogConfig_ReconcilesLegacyAndBufferedConfigs(t *testing.T) {
	tempDir := t.TempDir()
	database, err := store.OpenDB(filepath.Join(tempDir, "reconcile.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	ctx := context.Background()

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-leader-rec",
		Name:      "tako-master-01",
		IpAddress: "10.0.0.10",
		Role:      "leader",
		Status:    "online",
	})

	actionCh := make(chan string, 4)
	taskCh := make(chan *takov1.MasterTask, 4)
	sess := orch.RegisterAgentSession("node-leader-rec", taskCh)
	defer orch.UnregisterAgentSession("node-leader-rec")
	go func() {
		for task := range taskCh {
			if act := task.GetContainerAction(); act != nil {
				actionCh <- act.GetContainerId() + ":" + act.GetAction()
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					NodeId: "node-leader-rec",
					Result: &takov1.AgentTaskResult_ContainerActionResult{
						ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: "restarted"},
					},
				})
			}
		}
	}()

	// Case 1: Legacy traefik.yml without accessLog block
	legacyPath := filepath.Join(tempDir, "traefik-legacy.yml")
	legacyYAML := `global:
  checkNewVersion: false
api:
  dashboard: false
entryPoints:
  web:
    address: ":80"
`
	if err := os.WriteFile(legacyPath, []byte(legacyYAML), 0o644); err != nil {
		t.Fatalf("write legacy traefik.yml failed: %v", err)
	}

	changed, err := EnsureTraefikAccessLogConfigAt(ctx, orch, legacyPath)
	if err != nil {
		t.Fatalf("EnsureTraefikAccessLogConfigAt failed: %v", err)
	}
	if !changed {
		t.Fatalf("expected changed=true for legacy traefik.yml without accessLog")
	}

	updatedBytes, _ := os.ReadFile(legacyPath)
	updated := string(updatedBytes)
	if !strings.Contains(updated, "accessLog:") || !strings.Contains(updated, "format: json") {
		t.Fatalf("expected accessLog format: json in reconciled traefik.yml, got:\n%s", updated)
	}
	if strings.Contains(updated, "bufferingSize") {
		t.Fatalf("expected no bufferingSize in reconciled traefik.yml, got:\n%s", updated)
	}
	if !strings.Contains(updated, "entryPoints:") || !strings.Contains(updated, `address: ":80"`) {
		t.Fatalf("expected existing entryPoints preserved, got:\n%s", updated)
	}

	select {
	case gotAction := <-actionCh:
		if gotAction != "tako-traefik:restart" {
			t.Errorf("expected tako-traefik:restart action, got %q", gotAction)
		}
	default:
		// Wait briefly for async/sync dispatch
		t.Fatalf("expected tako-traefik:restart action to be dispatched to connected leader")
	}

	// Case 2: Re-running is idempotent (changed=false)
	changedAgain, err := EnsureTraefikAccessLogConfigAt(ctx, orch, legacyPath)
	if err != nil {
		t.Fatalf("second EnsureTraefikAccessLogConfigAt failed: %v", err)
	}
	if changedAgain {
		t.Fatalf("expected changed=false on already-reconciled traefik.yml")
	}

	// Case 3: Buffered traefik.yml with bufferingSize: 50 and default filePath -> strips both
	bufferedPath := filepath.Join(tempDir, "traefik-buffered.yml")
	bufferedYAML := `global:
  checkNewVersion: false
accessLog:
  filePath: "/etc/tako/traefik/access.log"
  format: json
  bufferingSize: 50
entryPoints:
  web:
    address: ":80"
`
	if err := os.WriteFile(bufferedPath, []byte(bufferedYAML), 0o644); err != nil {
		t.Fatalf("write buffered traefik.yml failed: %v", err)
	}
	changedBuf, err := EnsureTraefikAccessLogConfigAt(ctx, orch, bufferedPath)
	if err != nil || !changedBuf {
		t.Fatalf("expected buffered traefik.yml to reconcile cleanly; changed=%v err=%v", changedBuf, err)
	}
	bufUpdatedBytes, _ := os.ReadFile(bufferedPath)
	bufUpdated := string(bufUpdatedBytes)
	if strings.Contains(bufUpdated, "bufferingSize") || strings.Contains(bufUpdated, "filePath") {
		t.Fatalf("expected bufferingSize and default filePath removed, got:\n%s", bufUpdated)
	}
	if !strings.Contains(bufUpdated, "format: json") {
		t.Fatalf("expected format: json retained, got:\n%s", bufUpdated)
	}
}
