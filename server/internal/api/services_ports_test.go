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

func TestServicePortMappingsCreatePatchValidationAndDeployDispatch(t *testing.T) {
	tempDir := t.TempDir()
	database, err := store.OpenDB(filepath.Join(tempDir, "ports.db"))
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
		ID:          "prj-ports",
		Name:        "Ports Project",
		Slug:        "ports-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-ports",
		Name:      "node-ports",
		IpAddress: "127.0.0.1",
		Role:      "leader",
		Status:    "online",
	})

	// 1. Invalid portMappings rejected with 400
	invalidCases := []struct {
		name     string
		mappings []map[string]any
	}{
		{
			name: "zero hostPort",
			mappings: []map[string]any{
				{"hostPort": 0, "containerPort": 53, "protocol": "udp"},
			},
		},
		{
			name: "out of range containerPort",
			mappings: []map[string]any{
				{"hostPort": 53, "containerPort": 70000, "protocol": "tcp"},
			},
		},
		{
			name: "invalid protocol",
			mappings: []map[string]any{
				{"hostPort": 53, "containerPort": 53, "protocol": "sctp"},
			},
		},
		{
			name: "invalid hostIp",
			mappings: []map[string]any{
				{"hostPort": 53, "containerPort": 53, "protocol": "udp", "hostIp": "not-an-ip"},
			},
		},
		{
			name: "duplicate hostIp:hostPort/protocol",
			mappings: []map[string]any{
				{"hostPort": 53, "containerPort": 53, "protocol": "udp", "hostIp": "0.0.0.0"},
				{"hostPort": 53, "containerPort": 5353, "protocol": "udp"},
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run("Invalid_"+tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{
				"projectId":    "prj-ports",
				"nodeId":       "node-ports",
				"name":         "Bad Ports",
				"slug":         "bad-ports",
				"type":         "app",
				"image":        "adguard/adguardhome:latest",
				"ports":        []int{3000},
				"portMappings": tc.mappings,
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

	// 2. Create AdGuard Home with multi-port TCP + UDP + HTTP Traefik port 3000
	createBody, _ := json.Marshal(map[string]any{
		"projectId": "prj-ports",
		"nodeId":    "node-ports",
		"name":      "AdGuard Home",
		"slug":      "adguard",
		"type":      "app",
		"image":     "adguard/adguardhome:latest",
		"ports":     []int{3000},
		"domains":   []string{"dns.example.com"},
		"portMappings": []map[string]any{
			{"hostPort": 53, "containerPort": 53, "protocol": "udp"},
			{"hostPort": 53, "containerPort": 53, "protocol": "tcp"},
			{"hostPort": 853, "containerPort": 853}, // defaults: protocol=tcp, hostIp=0.0.0.0
		},
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(createBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	wCreate := httptest.NewRecorder()
	router.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", wCreate.Code, wCreate.Body.String())
	}

	var created ServiceResponse
	if err := json.Unmarshal(wCreate.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created failed: %v", err)
	}
	if len(created.PortMappings) != 3 {
		t.Fatalf("expected 3 portMappings, got %+v", created.PortMappings)
	}
	if created.PortMappings[0].Protocol != "udp" || created.PortMappings[0].HostIP != "0.0.0.0" {
		t.Errorf("unexpected mapping[0]: %+v", created.PortMappings[0])
	}
	if created.PortMappings[2].Protocol != "tcp" || created.PortMappings[2].HostIP != "0.0.0.0" {
		t.Errorf("expected default protocol=tcp hostIp=0.0.0.0 on mapping[2], got %+v", created.PortMappings[2])
	}

	// 3. PATCH portMappings updates persisted mappings
	patchBody, _ := json.Marshal(map[string]any{
		"portMappings": []map[string]any{
			{"hostPort": 53, "containerPort": 53, "protocol": "udp", "hostIp": "0.0.0.0"},
			{"hostPort": 53, "containerPort": 53, "protocol": "tcp", "hostIp": "0.0.0.0"},
			{"hostPort": 853, "containerPort": 853, "protocol": "tcp", "hostIp": "127.0.0.1"},
		},
	})
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+created.ID, bytes.NewReader(patchBody))
	reqPatch.Header.Set("Content-Type", "application/json")
	wPatch := httptest.NewRecorder()
	router.ServeHTTP(wPatch, reqPatch)
	if wPatch.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PATCH portMappings, got %d: %s", wPatch.Code, wPatch.Body.String())
	}

	// 3b. Verify GET /api/v1/services returns scanned portMappings
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/services", nil)
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /api/v1/services, got %d: %s", wList.Code, wList.Body.String())
	}
	var listed []ServiceResponse
	if err := json.Unmarshal(wList.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode service list failed: %v", err)
	}
	if len(listed) != 1 || len(listed[0].PortMappings) != 3 || listed[0].PortMappings[2].HostIP != "127.0.0.1" {
		t.Fatalf("expected GET /api/v1/services to include scanned portMappings, got %+v", listed)
	}

	// 4. Verify DeployRequest sends _TAKO_PORT_MAPPINGS to agent
	taskCh := make(chan *takov1.MasterTask, 4)
	sess := orch.RegisterAgentSession("node-ports", taskCh)
	defer orch.UnregisterAgentSession("node-ports")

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
		rawPM := deployReq.GetEnvVars()["_TAKO_PORT_MAPPINGS"]
		if rawPM == "" {
			t.Fatalf("expected _TAKO_PORT_MAPPINGS in DeployRequest env vars")
		}
		var dispatched []orchestrator.ServicePortMapping
		if err := json.Unmarshal([]byte(rawPM), &dispatched); err != nil {
			t.Fatalf("unmarshal _TAKO_PORT_MAPPINGS failed: %v", err)
		}
		if len(dispatched) != 3 || dispatched[2].HostIP != "127.0.0.1" {
			t.Fatalf("unexpected dispatched portMappings: %+v", dispatched)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for DeployRequest")
	}
}
