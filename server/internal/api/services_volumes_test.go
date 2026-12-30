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

func TestServiceVolumesCreatePatchValidationAndDeployDispatch(t *testing.T) {
	tempDir := t.TempDir()
	database, err := store.OpenDB(filepath.Join(tempDir, "volumes.db"))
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
		ID:          "prj-vol",
		Name:        "Vol Project",
		Slug:        "vol-project",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-vol",
		Name:      "node-vol",
		IpAddress: "127.0.0.1",
		Role:      "leader",
		Status:    "online",
	})

	// 1. Validation failures -> 400
	invalidPayloads := []struct {
		name    string
		volumes []map[string]any
	}{
		{
			name: "invalid type",
			volumes: []map[string]any{
				{"type": "tmpfs", "source": "myvol", "target": "/data"},
			},
		},
		{
			name: "relative target",
			volumes: []map[string]any{
				{"type": "volume", "source": "myvol", "target": "data"},
			},
		},
		{
			name: "target traversal",
			volumes: []map[string]any{
				{"type": "volume", "source": "myvol", "target": "/data/../etc"},
			},
		},
		{
			name: "invalid volume source chars",
			volumes: []map[string]any{
				{"type": "volume", "source": "../bad/name", "target": "/data"},
			},
		},
		{
			name: "relative bind source",
			volumes: []map[string]any{
				{"type": "bind", "source": "relative/path", "target": "/data"},
			},
		},
		{
			name: "bind source traversal",
			volumes: []map[string]any{
				{"type": "bind", "source": "/srv/../etc/passwd", "target": "/data"},
			},
		},
		{
			name: "empty source",
			volumes: []map[string]any{
				{"type": "volume", "source": "", "target": "/data"},
			},
		},
	}

	for _, tc := range invalidPayloads {
		t.Run("Invalid_"+tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{
				"projectId": "prj-vol",
				"nodeId":    "node-vol",
				"name":      "Bad Vol",
				"slug":      "bad-vol",
				"type":      "app",
				"image":     "vaultwarden/server:latest",
				"ports":     []int{80},
				"volumes":   tc.volumes,
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request for %s, got %d: %s", tc.name, w.Code, w.Body.String())
			}
		})
	}

	// 2. Create Vaultwarden service with named volume (/data) and readOnly bind mount
	createBody, _ := json.Marshal(map[string]any{
		"projectId": "prj-vol",
		"nodeId":    "node-vol",
		"name":      "Vaultwarden",
		"slug":      "vaultwarden",
		"type":      "app",
		"image":     "vaultwarden/server:latest",
		"ports":     []int{80},
		"volumes": []map[string]any{
			{"source": "vaultwarden-data", "target": "/data"}, // default type -> "volume"
			{"type": "bind", "source": "/etc/localtime", "target": "/etc/localtime", "readOnly": true},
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
		t.Fatalf("decode created service failed: %v", err)
	}
	if len(created.Volumes) != 2 {
		t.Fatalf("expected 2 volumes in create response, got %+v", created.Volumes)
	}
	if created.Volumes[0].Type != "volume" || created.Volumes[0].Source != "vaultwarden-data" || created.Volumes[0].Target != "/data" || created.Volumes[0].ReadOnly {
		t.Errorf("unexpected first volume: %+v", created.Volumes[0])
	}
	if created.Volumes[1].Type != "bind" || created.Volumes[1].Source != "/etc/localtime" || !created.Volumes[1].ReadOnly {
		t.Errorf("unexpected second volume: %+v", created.Volumes[1])
	}

	// 3. PATCH volumes updates persisted list
	patchBody, _ := json.Marshal(map[string]any{
		"volumes": []map[string]any{
			{"type": "volume", "source": "vaultwarden-data", "target": "/data", "readOnly": false},
			{"type": "bind", "source": "/srv/certs", "target": "/certs", "readOnly": true},
		},
	})
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+created.ID, bytes.NewReader(patchBody))
	reqPatch.Header.Set("Content-Type", "application/json")
	wPatch := httptest.NewRecorder()
	router.ServeHTTP(wPatch, reqPatch)
	if wPatch.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PATCH volumes, got %d: %s", wPatch.Code, wPatch.Body.String())
	}
	var patched ServiceResponse
	_ = json.Unmarshal(wPatch.Body.Bytes(), &patched)
	if len(patched.Volumes) != 2 || patched.Volumes[1].Source != "/srv/certs" {
		t.Fatalf("expected patched volumes, got %+v", patched.Volumes)
	}

	// 3b. Verify GET /api/v1/services, ListServicesByProject, and ListServicesByNode all scan volumes cleanly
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
	if len(listed) != 1 || len(listed[0].Volumes) != 2 || listed[0].Volumes[1].Source != "/srv/certs" {
		t.Fatalf("expected GET /api/v1/services to include scanned volumes, got %+v", listed)
	}
	byProj, err := orch.Queries().ListServicesByProject(ctx, "prj-vol")
	if err != nil || len(byProj) != 1 || byProj[0].Volumes == "" {
		t.Fatalf("ListServicesByProject failed: err=%v len=%d", err, len(byProj))
	}
	byNode, err := orch.Queries().ListServicesByNode(ctx, "node-vol")
	if err != nil || len(byNode) != 1 || byNode[0].Volumes == "" {
		t.Fatalf("ListServicesByNode failed: err=%v len=%d", err, len(byNode))
	}

	// 4. Verify DeployRequest dispatches _TAKO_VOLUMES to agent
	taskCh := make(chan *takov1.MasterTask, 4)
	sess := orch.RegisterAgentSession("node-vol", taskCh)
	defer orch.UnregisterAgentSession("node-vol")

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
		rawVols := deployReq.GetEnvVars()["_TAKO_VOLUMES"]
		if rawVols == "" {
			t.Fatalf("expected _TAKO_VOLUMES in DeployRequest env vars, got empty")
		}
		var dispatched []orchestrator.ServiceVolume
		if err := json.Unmarshal([]byte(rawVols), &dispatched); err != nil {
			t.Fatalf("unmarshal _TAKO_VOLUMES failed: %v", err)
		}
		if len(dispatched) != 2 || dispatched[0].Source != "vaultwarden-data" || dispatched[1].Source != "/srv/certs" || !dispatched[1].ReadOnly {
			t.Fatalf("unexpected dispatched volumes: %+v", dispatched)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for DeployRequest")
	}
}
