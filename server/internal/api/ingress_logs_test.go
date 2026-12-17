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
)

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

	if err := store.Migrate(database); err != nil {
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
	if err := store.Migrate(database); err != nil {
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
