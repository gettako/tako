package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gettako.dev/tako/internal/testutil"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	dbStore "gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestNodeTraefikConfigurationAPI(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	// Register a test node
	regResp, err := testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{
		NodeId:        "node-traefik-01",
		Name:          "tako-edge-node",
		IpAddress:     "192.168.1.100",
		CpuTotalCores: 4,
		MemoryTotalMb: 8192,
		DiskTotalGb:   100,
		DockerVersion: "26.1.0",
		Os:            "linux",
		KernelVersion: "6.8.0",
	})
	if err != nil {
		t.Fatalf("RegisterNode failed: %v", err)
	}
	nodeID := regResp.NodeId

	// 1. GET /api/v1/nodes/{id}/traefik -> returns default config
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+nodeID+"/traefik", nil)
	getW := httptest.NewRecorder()
	router.ServeHTTP(getW, getReq)
	if getW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET node traefik, got %d: %s", getW.Code, getW.Body.String())
	}

	var cfg NodeTraefikConfig
	if err := json.Unmarshal(getW.Body.Bytes(), &cfg); err != nil {
		t.Fatalf("failed to decode node traefik config: %v", err)
	}
	if !cfg.Enabled || cfg.HTTPPort != 80 || cfg.HTTPSPort != 443 {
		t.Errorf("unexpected default traefik config: %+v", cfg)
	}
	if cfg.NodeID != nodeID {
		t.Errorf("expected node ID %s, got %s", nodeID, cfg.NodeID)
	}

	// 2. PUT /api/v1/nodes/{id}/traefik with identical ports -> returns 400
	badPortPayload, _ := json.Marshal(NodeTraefikConfig{
		HTTPPort:  80,
		HTTPSPort: 80, // Identical ports!
	})
	badPortReq := httptest.NewRequest(http.MethodPut, "/api/v1/nodes/"+nodeID+"/traefik", bytes.NewReader(badPortPayload))
	badPortReq.Header.Set("Content-Type", "application/json")
	badPortW := httptest.NewRecorder()
	router.ServeHTTP(badPortW, badPortReq)
	if badPortW.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for identical ports, got %d", badPortW.Code)
	}

	// 3. PUT /api/v1/nodes/{id}/traefik with valid configuration -> returns 200
	validPayload, _ := json.Marshal(NodeTraefikConfig{
		Enabled:          true,
		HTTPPort:         80,
		HTTPSPort:        443,
		DashboardEnabled: true,
		DashboardPort:    8080,
		AcmeEmail:        "ops@mycompany.dev",
		LogLevel:         "DEBUG",
		AccessLogEnabled: true,
		ForceHTTPS:       true,
		DynamicConfigDir: "/etc/tako/traefik/dynamic",
		CertResolver:     "letsencrypt",
		MetricsEnabled:   true,
	})
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/nodes/"+nodeID+"/traefik", bytes.NewReader(validPayload))
	putReq.Header.Set("Content-Type", "application/json")
	putW := httptest.NewRecorder()
	router.ServeHTTP(putW, putReq)
	if putW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for valid PUT traefik config, got %d: %s", putW.Code, putW.Body.String())
	}

	var updatedCfg NodeTraefikConfig
	if err := json.Unmarshal(putW.Body.Bytes(), &updatedCfg); err != nil {
		t.Fatalf("failed to parse updated config: %v", err)
	}
	if !updatedCfg.DashboardEnabled || updatedCfg.LogLevel != "DEBUG" || updatedCfg.AcmeEmail != "ops@mycompany.dev" {
		t.Errorf("unexpected updated config: %+v", updatedCfg)
	}

	// 4. POST /api/v1/nodes/{id}/traefik/reload -> dispatches nothing: the file
	// provider applies changes on its own, so the route must not claim a reload.
	reloadReq := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/"+nodeID+"/traefik/reload", nil)
	reloadW := httptest.NewRecorder()
	router.ServeHTTP(reloadW, reloadReq)
	if reloadW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for reload traefik, got %d: %s", reloadW.Code, reloadW.Body.String())
	}
	var reloadResp map[string]any
	_ = json.Unmarshal(reloadW.Body.Bytes(), &reloadResp)
	if reloadResp["reloaded"] != false {
		t.Errorf("expected reloaded=false, got %v", reloadResp["reloaded"])
	}

	// 4b. POST /api/v1/nodes/{id}/traefik/upgrade -> dispatches upgrade sequence and returns 200/202
	upTasks := make(chan *takov1.MasterTask, 4)
	upSess := orch.RegisterAgentSession(nodeID, upTasks)
	defer orch.UnregisterAgentSession(nodeID)
	go func() {
		for task := range upTasks {
			upSess.HandleResult(&takov1.AgentTaskResult{
				TaskId: task.GetTaskId(),
				Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: &takov1.ContainerActionResponse{Success: true}},
			})
		}
	}()
	defer close(upTasks)
	upgradeReq := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/"+nodeID+"/traefik/upgrade", nil)
	upgradeW := httptest.NewRecorder()
	router.ServeHTTP(upgradeW, upgradeReq)
	if upgradeW.Code != http.StatusOK && upgradeW.Code != http.StatusAccepted {
		t.Fatalf("expected 200 or 202 for upgrade traefik, got %d: %s", upgradeW.Code, upgradeW.Body.String())
	}
	var upgradeResp map[string]any
	_ = json.Unmarshal(upgradeW.Body.Bytes(), &upgradeResp)
	if upgradeResp["success"] != true {
		t.Errorf("expected upgrade success=true, got %v", upgradeResp["success"])
	}

	// 5. GET /api/v1/nodes/non-existent-node/traefik -> returns 404
	notFoundReq := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/non-existent/traefik", nil)
	notFoundW := httptest.NewRecorder()
	router.ServeHTTP(notFoundW, notFoundReq)
	if notFoundW.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found for missing node, got %d", notFoundW.Code)
	}

	// 6. Verify audit log was recorded for the update; reload dispatches nothing and writes none
	auditReq := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	auditW := httptest.NewRecorder()
	router.ServeHTTP(auditW, auditReq)
	if auditW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for audit logs, got %d", auditW.Code)
	}
	var logs []AuditLogResponse
	_ = json.Unmarshal(auditW.Body.Bytes(), &logs)
	hasUpdate := false
	for _, l := range logs {
		if l.Action == "update_node_traefik_config" {
			hasUpdate = true
		}
		if l.Action == "reload_node_traefik" {
			t.Errorf("reload dispatched nothing, so it must not write an audit log")
		}
	}
	if !hasUpdate {
		t.Errorf("expected audit log for update")
	}
}

func TestNodeTraefikFilesAPI(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	regResp, err := testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{
		NodeId:        "node-files-01",
		Name:          "tako-files-node",
		Role:          "leader",
		IpAddress:     "192.168.1.101",
		CpuTotalCores: 4,
		MemoryTotalMb: 8192,
		DiskTotalGb:   100,
		DockerVersion: "26.1.0",
		Os:            "linux",
		KernelVersion: "6.8.0",
	})
	if err != nil {
		t.Fatalf("RegisterNode failed: %v", err)
	}
	nodeID := regResp.NodeId

	// 1. GET /api/v1/nodes/{id}/traefik/files -> returns traefik.yml (static config always present, no fake files)
	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+nodeID+"/traefik/files", nil)
	listW := httptest.NewRecorder()
	router.ServeHTTP(listW, listReq)
	if listW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for list files, got %d: %s", listW.Code, listW.Body.String())
	}
	var files []TraefikConfigFile
	if err := json.Unmarshal(listW.Body.Bytes(), &files); err != nil {
		t.Fatalf("failed to decode files list: %v", err)
	}
	if len(files) != 1 || files[0].Name != "traefik.yml" {
		t.Fatalf("expected 1 file (traefik.yml) initially, got %d: %+v", len(files), files)
	}
	if files[0].Path != "/etc/tako/traefik/traefik.yml" {
		t.Errorf("expected path /etc/tako/traefik/traefik.yml, got %s", files[0].Path)
	}

	// 2. Assign domain to console via domain_settings -> tako.yml appears alongside traefik.yml
	_, err = orch.Queries().SetSetting(context.Background(), dbStore.SetSettingParams{
		Key:   "domain_settings",
		Value: `{"domain":"console.gettako.dev"}`,
	})
	if err != nil {
		t.Fatalf("failed to set domain_settings: %v", err)
	}

	listReq2 := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+nodeID+"/traefik/files", nil)
	listW2 := httptest.NewRecorder()
	router.ServeHTTP(listW2, listReq2)
	if listW2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for list files, got %d: %s", listW2.Code, listW2.Body.String())
	}
	var filesAfterDomain []TraefikConfigFile
	if err := json.Unmarshal(listW2.Body.Bytes(), &filesAfterDomain); err != nil {
		t.Fatalf("failed to decode files list: %v", err)
	}
	if len(filesAfterDomain) != 2 {
		t.Fatalf("expected exactly 2 files (traefik.yml & tako.yml) after domain assignment, got %d", len(filesAfterDomain))
	}
	if filesAfterDomain[0].Name != "traefik.yml" || filesAfterDomain[1].Name != "tako.yml" {
		t.Fatalf("expected [traefik.yml, tako.yml], got [%s, %s]", filesAfterDomain[0].Name, filesAfterDomain[1].Name)
	}

	// Verify traefik.yml cannot be deleted -> 400 Bad Request
	delTraefikReq := httptest.NewRequest(http.MethodDelete, "/api/v1/nodes/"+nodeID+"/traefik/files/traefik.yml", nil)
	delTraefikW := httptest.NewRecorder()
	router.ServeHTTP(delTraefikW, delTraefikReq)
	if delTraefikW.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when attempting to delete traefik.yml, got %d", delTraefikW.Code)
	}

	// Verify tako.yml content contains console.gettako.dev
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+nodeID+"/traefik/files/tako.yml", nil)
	getW := httptest.NewRecorder()
	router.ServeHTTP(getW, getReq)
	if getW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for get file, got %d", getW.Code)
	}
	var fileContent TraefikConfigFileContent
	if err := json.Unmarshal(getW.Body.Bytes(), &fileContent); err != nil {
		t.Fatalf("failed to decode file content: %v", err)
	}
	if fileContent.Name != "tako.yml" || !strings.Contains(fileContent.Content, "console.gettako.dev") {
		t.Errorf("unexpected file content: %+v", fileContent)
	}

	// 3. Path traversal attack protection -> returns 400 Bad Request
	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+nodeID+"/traefik/files/..%2F..%2Fpasswd.yml", nil)
	badW := httptest.NewRecorder()
	router.ServeHTTP(badW, badReq)
	if badW.Code != http.StatusBadRequest && badW.Code != http.StatusNotFound {
		t.Errorf("expected 400 or 404 for path traversal attempt, got %d", badW.Code)
	}

	// 4. PUT /api/v1/nodes/{id}/traefik/files/custom-routing.yml -> creates new custom dynamic file
	newFilePayload, _ := json.Marshal(SaveTraefikFileRequest{
		Content: "http:\n  routers:\n    custom-app:\n      rule: Host(`api.example.com`)\n      service: custom-svc\n",
	})
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/nodes/"+nodeID+"/traefik/files/custom-routing.yml", bytes.NewReader(newFilePayload))
	putReq.Header.Set("Content-Type", "application/json")
	putW := httptest.NewRecorder()
	router.ServeHTTP(putW, putReq)
	if putW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for save file, got %d: %s", putW.Code, putW.Body.String())
	}
	var saved TraefikConfigFileContent
	_ = json.Unmarshal(putW.Body.Bytes(), &saved)
	if saved.Name != "custom-routing.yml" || !saved.IsCustom {
		t.Errorf("unexpected saved file item: %+v", saved)
	}

	// 5. DELETE /api/v1/nodes/{id}/traefik/files/custom-routing.yml -> deletes file
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/nodes/"+nodeID+"/traefik/files/custom-routing.yml", nil)
	delW := httptest.NewRecorder()
	router.ServeHTTP(delW, delReq)
	if delW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for delete file, got %d: %s", delW.Code, delW.Body.String())
	}

	// 6. Verify file is now deleted (404)
	getDelReq := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+nodeID+"/traefik/files/custom-routing.yml", nil)
	getDelW := httptest.NewRecorder()
	router.ServeHTTP(getDelW, getDelReq)
	if getDelW.Code != http.StatusNotFound {
		t.Errorf("expected 404 Not Found after deletion, got %d", getDelW.Code)
	}

	// 7. Verify audit logs recorded save and delete actions
	auditReq := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	auditW := httptest.NewRecorder()
	router.ServeHTTP(auditW, auditReq)
	var logs []AuditLogResponse
	_ = json.Unmarshal(auditW.Body.Bytes(), &logs)
	hasSaveFile := false
	hasDeleteFile := false
	for _, l := range logs {
		if l.Action == "save_node_traefik_file" {
			hasSaveFile = true
		}
		if l.Action == "delete_node_traefik_file" {
			hasDeleteFile = true
		}
	}
	if !hasSaveFile || !hasDeleteFile {
		t.Errorf("expected audit logs for save (%v) and delete (%v)", hasSaveFile, hasDeleteFile)
	}
}

func TestUpdateNodeEndpoint(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-token")
	router := newTestRouter(t, db, orch)

	// Register a node with public IP in both fields initially
	nodeID := "node-spec-test"
	regReq := &takov1.RegisterNodeRequest{
		NodeId:        nodeID,
		Name:          "Initial Name",
		IpAddress:     "43.156.243.241",
		PublicIp:      "43.156.243.241",
		Role:          "worker",
		CpuTotalCores: 4,
		MemoryTotalMb: 7620,
		DiskTotalGb:   100,
		DockerVersion: "26.1.0",
		Os:            "Ubuntu 22.04 LTS",
		KernelVersion: "5.15.0-generic",
	}
	_, err = testutil.RegisterNode(orch, context.Background(), regReq)
	if err != nil {
		t.Fatalf("failed to register node: %v", err)
	}

	// Update node with correct private IP
	updatePayload := `{"name":"Tako Worker 01","ip_address":"10.3.19.31","public_ip":"43.156.243.241"}`
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/"+nodeID, bytes.NewBufferString(updatePayload))
	patchReq.Header.Set("Content-Type", "application/json")
	patchW := httptest.NewRecorder()
	router.ServeHTTP(patchW, patchReq)

	if patchW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PATCH node, got %d: %s", patchW.Code, patchW.Body.String())
	}

	var res NodeResponse
	if err := json.Unmarshal(patchW.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if res.Name != "Tako Worker 01" {
		t.Errorf("expected updated name 'Tako Worker 01', got '%s'", res.Name)
	}
	if res.IPAddress != "10.3.19.31" {
		t.Errorf("expected updated ip_address '10.3.19.31', got '%s'", res.IPAddress)
	}
	if res.PublicIP != "43.156.243.241" {
		t.Errorf("expected public_ip '43.156.243.241', got '%s'", res.PublicIP)
	}
}

func TestRebootNodeEndpoint(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-token")
	router := newTestRouter(t, db, orch)

	nodeID := "node-reboot-test"
	regReq := &takov1.RegisterNodeRequest{
		NodeId:        nodeID,
		Name:          "Reboot Target",
		IpAddress:     "10.3.19.31",
		PublicIp:      "43.156.243.241",
		Role:          "worker",
		CpuTotalCores: 4,
		MemoryTotalMb: 7620,
		DiskTotalGb:   100,
		DockerVersion: "26.1.0",
		Os:            "Ubuntu 22.04 LTS",
		KernelVersion: "5.15.0-generic",
	}
	_, err = testutil.RegisterNode(orch, context.Background(), regReq)
	if err != nil {
		t.Fatalf("failed to register node: %v", err)
	}

	// POST /api/v1/nodes/{id}/reboot
	rebootReq := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/"+nodeID+"/reboot", nil)
	rebootW := httptest.NewRecorder()
	router.ServeHTTP(rebootW, rebootReq)

	if rebootW.Code != http.StatusOK && rebootW.Code != http.StatusAccepted {
		t.Fatalf("expected 200 or 202 for reboot node, got %d: %s", rebootW.Code, rebootW.Body.String())
	}

	var res map[string]any
	if err := json.Unmarshal(rebootW.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if res["success"] != true {
		t.Errorf("expected success: true, got %v", res)
	}

	// Verify node status was transitioned to offline
	updatedNode, err := orch.Queries().GetNodeByID(context.Background(), nodeID)
	if err != nil {
		t.Fatalf("failed to get node: %v", err)
	}
	if updatedNode.Status != "offline" {
		t.Errorf("expected status 'offline', got '%s'", updatedNode.Status)
	}

	// Verify audit log recorded reboot
	auditReq := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	auditW := httptest.NewRecorder()
	router.ServeHTTP(auditW, auditReq)
	var logs []AuditLogResponse
	_ = json.Unmarshal(auditW.Body.Bytes(), &logs)
	foundRebootAudit := false
	for _, l := range logs {
		if l.Action == "reboot_node" && l.TargetID == nodeID {
			foundRebootAudit = true
		}
	}
	if !foundRebootAudit {
		t.Errorf("expected reboot_node audit log entry")
	}
}

func TestNodeOffline_ServicesImpact(t *testing.T) {
	memDB, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer memDB.Close()
	if err := store.Migrate(memDB); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	bus := events.NewBus()
	orch := orchestrator.New(memDB, bus, "test-secret")
	router := newTestRouter(t, memDB, orch)
	ctx := context.Background()

	// 1. Create a node
	nodeID := "node-vps-test"
	_, err = orch.Queries().CreateNode(ctx, dbStore.CreateNodeParams{
		ID:            nodeID,
		Name:          "vps-worker-01",
		IpAddress:     "10.0.0.99",
		PublicIp:      "54.12.34.56",
		Role:          "worker",
		CpuTotalCores: 4,
		MemoryTotalMb: 8192,
		DiskTotalGb:   100,
		DockerVersion: "24.0.5",
		Os:            "Ubuntu 22.04",
		KernelVersion: "5.15.0",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// Set node status to online initially
	_ = orch.Queries().UpdateNodeStatus(ctx, dbStore.UpdateNodeStatusParams{
		ID:     nodeID,
		Status: "online",
	})

	// 2. Create a project
	prj, err := orch.Queries().CreateProject(ctx, dbStore.CreateProjectParams{
		ID:          "prj-vps-test",
		Name:        "VPS App",
		Slug:        "vps-app",
		Description: "Testing VPS offline",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}

	// 3. Create a service hosted on this node
	srvID := "srv-vps-test"
	_, err = orch.Queries().CreateService(ctx, dbStore.CreateServiceParams{
		ID:            srvID,
		ProjectID:     prj.ID,
		NodeID:        nodeID,
		Name:          "web-api",
		Slug:          "web-api",
		Type:          "app",
		Status:        "healthy",
		Repository:    "github.com/test/repo",
		Branch:        "main",
		Dockerfile:    "Dockerfile",
		Ports:         "[]",
		Replicas:      1,
		CpuLimit:      1.0,
		MemoryLimitMb: 512,
		PublishToHost: 1,
	})
	if err != nil {
		t.Fatalf("CreateService failed: %v", err)
	}

	// Verify service is initially healthy
	req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srvID, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var sResp ServiceResponse
	_ = json.Unmarshal(w.Body.Bytes(), &sResp)
	if sResp.Status != "healthy" {
		t.Errorf("expected initial status healthy, got %s", sResp.Status)
	}

	// 4. VPS is deleted / goes offline!
	_ = orch.Queries().UpdateNodeStatus(ctx, dbStore.UpdateNodeStatusParams{
		ID:     nodeID,
		Status: "offline",
	})
	_, err = orch.Queries().MarkServicesUnhealthyByNode(ctx, nodeID)
	if err != nil {
		t.Fatalf("MarkServicesUnhealthyByNode failed: %v", err)
	}

	// 5. Query GET /api/v1/services/{id} -> MUST be unhealthy, not healthy!
	req = httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srvID, nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &sResp)
	if sResp.Status != "unhealthy" {
		t.Errorf("expected service status 'unhealthy' after node went offline, got '%s'", sResp.Status)
	}
	if sResp.NodeName != "vps-worker-01" {
		t.Errorf("expected nodeName 'vps-worker-01', got '%s'", sResp.NodeName)
	}

	// 6. Query GET /api/v1/services -> list must also report service as unhealthy!
	req = httptest.NewRequest(http.MethodGet, "/api/v1/services", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var listResp []ServiceResponse
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	var foundSrv *ServiceResponse
	for _, s := range listResp {
		if s.ID == srvID {
			foundSrv = &s
			break
		}
	}
	if foundSrv == nil || foundSrv.Status != "unhealthy" {
		t.Errorf("expected service in list to be 'unhealthy', got %+v", foundSrv)
	}

	// 7. Query GET /api/v1/projects/{id} -> Project should be unhealthy with 0 healthy services
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+prj.ID, nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var pResp ProjectResponse
	_ = json.Unmarshal(w.Body.Bytes(), &pResp)
	if pResp.HealthyServicesCount != 0 {
		t.Errorf("expected 0 healthy services, got %d", pResp.HealthyServicesCount)
	}
	if pResp.Status != "unhealthy" {
		t.Errorf("expected project status 'unhealthy', got '%s'", pResp.Status)
	}
}

func TestNodeDeletion_WithWorkloadsAndForce(t *testing.T) {
	memDB, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer memDB.Close()
	if err := store.Migrate(memDB); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	bus := events.NewBus()
	orch := orchestrator.New(memDB, bus, "test-secret")
	router := newTestRouter(t, memDB, orch)
	ctx := context.Background()

	// 1. Create node
	nodeID := "node-del-test"
	_, err = orch.Queries().CreateNode(ctx, dbStore.CreateNodeParams{
		ID:            nodeID,
		Name:          "node-to-delete",
		IpAddress:     "10.0.0.77",
		Role:          "worker",
		CpuTotalCores: 2,
		MemoryTotalMb: 4096,
		DiskTotalGb:   50,
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// 2. Create project & service on this node
	prj, _ := orch.Queries().CreateProject(ctx, dbStore.CreateProjectParams{
		ID:   "prj-del-test",
		Name: "Prj Del",
		Slug: "prj-del",
	})
	srvID := "srv-del-test"
	_, _ = orch.Queries().CreateService(ctx, dbStore.CreateServiceParams{
		ID:        srvID,
		ProjectID: prj.ID,
		NodeID:    nodeID,
		Name:      "web-del",
		Slug:      "web-del",
	})

	// 3. Attempt DELETE without force -> should be rejected with 400
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/nodes/"+nodeID, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when deleting node with active services, got %d: %s", w.Code, w.Body.String())
	}

	// 4. Attempt DELETE with force=true -> should succeed with 200
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/nodes/"+nodeID+"?force=true", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for force delete node, got %d: %s", w.Code, w.Body.String())
	}

	// 5. Verify node no longer exists
	_, err = orch.Queries().GetNodeByID(ctx, nodeID)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("expected node to be deleted, got err: %v", err)
	}

	// 6. Verify service was cleaned up
	_, err = orch.Queries().GetServiceByID(ctx, srvID)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("expected orphaned service to be cleaned up, got err: %v", err)
	}

	// 7. Master node deletion must be rejected with 400 Bad Request
	masterID := "node-leader-immortal"
	_, err = orch.Queries().CreateNode(ctx, dbStore.CreateNodeParams{
		ID:        masterID,
		Name:      "master-node",
		IpAddress: "10.0.0.1",
		Role:      "leader",
	})
	if err != nil {
		t.Fatalf("CreateNode failed for master node: %v", err)
	}

	masterDelReq := httptest.NewRequest(http.MethodDelete, "/api/v1/nodes/"+masterID+"?force=true", nil)
	masterDelW := httptest.NewRecorder()
	router.ServeHTTP(masterDelW, masterDelReq)
	if masterDelW.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when deleting master node, got %d: %s", masterDelW.Code, masterDelW.Body.String())
	}
}

func TestTraefikAccessLogsAPI(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "access.log")
	sampleLine := `{"StartUTC":"2026-06-07T10:00:01Z","ClientHost":"127.0.0.1","RequestMethod":"GET","RequestPath":"/health","RequestProtocol":"HTTP/1.1","DownstreamStatus":200,"Duration":1500000,"RequestHost":"web-service.gettako.cloud","RouterName":"web-service-secure@file","ServiceName":"web-service"}` + "\n"
	if err := os.WriteFile(logPath, []byte(sampleLine), 0o644); err != nil {
		t.Fatalf("failed to write sample access log: %v", err)
	}
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", logPath)

	memDB, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer memDB.Close()
	if err := store.Migrate(memDB); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	bus := events.NewBus()
	orch := orchestrator.New(memDB, bus, "test-secret")
	router := newTestRouter(t, memDB, orch)
	ctx := context.Background()

	// 1. Create node & service
	nodeID := "node-traefik-logs-01"
	_, _ = orch.Queries().CreateNode(ctx, dbStore.CreateNodeParams{
		ID:        nodeID,
		Name:      "traefik-logger-node",
		IpAddress: "127.0.0.1",
		Role:      "leader",
	})
	prj, _ := orch.Queries().CreateProject(ctx, dbStore.CreateProjectParams{
		ID:   "prj-logs",
		Name: "Logs Project",
		Slug: "logs-prj",
	})
	srv, _ := orch.Queries().CreateService(ctx, dbStore.CreateServiceParams{
		ID:        "srv-log-test",
		ProjectID: prj.ID,
		NodeID:    nodeID,
		Name:      "web-service",
		Slug:      "web-service",
		Status:    "healthy",
		Ports:     "[80]",
	})

	// 2. GET /api/v1/nodes/{id}/traefik/access-logs
	req := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+nodeID+"/traefik/access-logs", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for node access logs, got %d: %s", w.Code, w.Body.String())
	}

	var logs []TraefikAccessLogEntry
	if err := json.Unmarshal(w.Body.Bytes(), &logs); err != nil {
		t.Fatalf("failed to decode access logs: %v", err)
	}
	if len(logs) == 0 {
		t.Fatalf("expected access log entries, got 0")
	}

	// 3. Status filter GET /api/v1/nodes/{id}/traefik/access-logs?status=2xx
	reqFilter := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+nodeID+"/traefik/access-logs?status=2xx", nil)
	wFilter := httptest.NewRecorder()
	router.ServeHTTP(wFilter, reqFilter)

	if wFilter.Code != http.StatusOK {
		t.Fatalf("expected 200 for filtered logs, got %d", wFilter.Code)
	}
	var filteredLogs []TraefikAccessLogEntry
	_ = json.Unmarshal(wFilter.Body.Bytes(), &filteredLogs)
	for _, entry := range filteredLogs {
		if entry.StatusCode < 200 || entry.StatusCode >= 300 {
			t.Errorf("expected only 2xx status codes, got %d", entry.StatusCode)
		}
	}

	// 4. GET /api/v1/services/{id}/access-logs
	reqSrv := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/access-logs", nil)
	wSrv := httptest.NewRecorder()
	router.ServeHTTP(wSrv, reqSrv)

	if wSrv.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for service access logs, got %d: %s", wSrv.Code, wSrv.Body.String())
	}
	var srvLogs []TraefikAccessLogEntry
	_ = json.Unmarshal(wSrv.Body.Bytes(), &srvLogs)
	if len(srvLogs) == 0 {
		t.Fatalf("expected service access logs, got 0")
	}
	for _, entry := range srvLogs {
		if entry.ServiceName != srv.Slug {
			t.Errorf("expected serviceName '%s', got '%s'", srv.Slug, entry.ServiceName)
		}
	}
}
