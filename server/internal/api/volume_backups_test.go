package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestVolumeBackups_CRUDTriggerRestoreAndRetention(t *testing.T) {
	dbConn, err := store.OpenDB(filepath.Join(t.TempDir(), "vol_backups.db"))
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

	// Mock S3 server supporting presigned PUT, presigned GET, and DELETE
	var s3Mu sync.Mutex
	s3Objects := map[string][]byte{}
	var s3Deletes []string
	s3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			if r.URL.Query().Get("X-Amz-Signature") == "" {
				http.Error(w, "missing presigned signature", http.StatusForbidden)
				return
			}
			body, _ := io.ReadAll(r.Body)
			s3Mu.Lock()
			s3Objects[r.URL.Path] = body
			s3Mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			if r.URL.Query().Get("X-Amz-Signature") == "" {
				http.Error(w, "missing presigned signature", http.StatusForbidden)
				return
			}
			s3Mu.Lock()
			data, ok := s3Objects[r.URL.Path]
			s3Mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodDelete:
			s3Mu.Lock()
			delete(s3Objects, r.URL.Path)
			s3Deletes = append(s3Deletes, r.URL.Path)
			s3Mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer s3Srv.Close()

	// Configure S3 bucket in settings
	bucketPayload, _ := json.Marshal(map[string]any{
		"value": []S3BucketConfig{
			{
				ID:              "bkt-vol-1",
				Name:            "Primary S3",
				Endpoint:        s3Srv.URL,
				Region:          "us-east-1",
				Bucket:          "tako-vols",
				AccessKeyID:     "AKIAVOLTEST",
				SecretAccessKey: "SECRETVOLTEST",
				IsDefault:       true,
			},
		},
	})
	wBkt := httptest.NewRecorder()
	reqBkt := httptest.NewRequest(http.MethodPut, "/api/v1/settings/s3_buckets", bytes.NewReader(bucketPayload))
	reqBkt.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wBkt, reqBkt)
	if wBkt.Code != http.StatusOK {
		t.Fatalf("configure s3 bucket failed: %d %s", wBkt.Code, wBkt.Body.String())
	}

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-vb", Name: "master", Role: "leader", Status: "online"})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID: "proj-vb", Name: "Apps", Slug: "apps", Environment: "production", Status: "healthy", Tags: "[]",
	})
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: proj.ID,
		NodeID:    "node-vb",
		Name:      "Vaultwarden",
		Slug:      "vaultwarden",
		Type:      "app",
		Image:     "vaultwarden/server:latest",
		Ports:     []int32{80},
		Volumes: []orchestrator.ServiceVolume{
			{Type: "volume", Source: "vw_data", Target: "/data"},
		},
	})
	if err != nil {
		t.Fatalf("CreateService failed: %v", err)
	}

	// 1. Reject dangerous system bind mount path (400)
	badCfgBody, _ := json.Marshal(map[string]any{
		"volumeSource": "/etc",
		"volumeTarget": "/data",
		"volumeType":   "bind",
		"cronSchedule": "0 3 * * *",
	})
	wBadCfg := httptest.NewRecorder()
	reqBadCfg := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/configs", bytes.NewReader(badCfgBody))
	reqBadCfg.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wBadCfg, reqBadCfg)
	if wBadCfg.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting /etc bind source, got %d: %s", wBadCfg.Code, wBadCfg.Body.String())
	}

	// 2. Create valid volume backup config with retentionCount = 2
	cfgBody, _ := json.Marshal(map[string]any{
		"volumeSource":        "vw_data",
		"volumeTarget":        "/data",
		"volumeType":          "volume",
		"enabled":             true,
		"cronSchedule":        "0 3 * * *",
		"retentionCount":      2,
		"destinationBucketId": "bkt-vol-1",
		"prefix":              "prod-vols",
	})
	wCfg := httptest.NewRecorder()
	reqCfg := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/configs", bytes.NewReader(cfgBody))
	reqCfg.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wCfg, reqCfg)
	if wCfg.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating config, got %d: %s", wCfg.Code, wCfg.Body.String())
	}
	var createdCfg VolumeBackupConfigResponse
	_ = json.Unmarshal(wCfg.Body.Bytes(), &createdCfg)
	if createdCfg.ID == "" || createdCfg.RetentionCount != 2 || !createdCfg.Enabled {
		t.Fatalf("unexpected created config: %+v", createdCfg)
	}

	// Register mock agent that executes presigned PUT on volume-backup and records exact action sequence
	taskCh := make(chan *takov1.MasterTask, 32)
	sess := orch.RegisterAgentSession("node-vb", taskCh)
	defer orch.UnregisterAgentSession("node-vb")

	var actMu sync.Mutex
	var actionLog []string
	var lastRestoreChecksum string

	go func() {
		for task := range taskCh {
			actReq := task.GetContainerAction()
			if actReq == nil {
				continue
			}
			action := actReq.GetAction()
			resp := &takov1.ContainerActionResponse{Success: true, Message: "ok"}

			switch {
			case strings.HasPrefix(action, "volume-backup:"):
				actMu.Lock()
				actionLog = append(actionLog, "volume-backup")
				actMu.Unlock()
				var payload struct {
					PresignedPutURL string `json:"presignedPutUrl"`
				}
				_ = json.Unmarshal([]byte(strings.TrimPrefix(action, "volume-backup:")), &payload)
				if payload.PresignedPutURL == "" {
					resp = &takov1.ContainerActionResponse{Success: false, Message: "missing presignedPutUrl"}
				} else {
					putReq, _ := http.NewRequest(http.MethodPut, payload.PresignedPutURL, bytes.NewReader([]byte("fake-tar-gz-bytes")))
					putResp, err := http.DefaultClient.Do(putReq)
					if err != nil || putResp.StatusCode >= 300 {
						resp = &takov1.ContainerActionResponse{Success: false, Message: "presigned put failed"}
					} else {
						_ = putResp.Body.Close()
						resJSON, _ := json.Marshal(map[string]any{
							"sizeBytes":     17,
							"checksum":      "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
							"storageSource": "s3",
						})
						resp = &takov1.ContainerActionResponse{Success: true, Message: string(resJSON)}
					}
				}
			case strings.HasPrefix(action, "volume-restore:"):
				actMu.Lock()
				actionLog = append(actionLog, "volume-restore")
				actMu.Unlock()
				var payload struct {
					PresignedGetURL  string `json:"presignedGetUrl"`
					ExpectedChecksum string `json:"expectedChecksum"`
				}
				_ = json.Unmarshal([]byte(strings.TrimPrefix(action, "volume-restore:")), &payload)
				actMu.Lock()
				lastRestoreChecksum = payload.ExpectedChecksum
				actMu.Unlock()
				getResp, err := http.Get(payload.PresignedGetURL)
				if err != nil || getResp.StatusCode >= 300 {
					resp = &takov1.ContainerActionResponse{Success: false, Message: "presigned get failed"}
				} else {
					_ = getResp.Body.Close()
					resp = &takov1.ContainerActionResponse{Success: true, Message: "volume restored"}
				}
			default:
				actMu.Lock()
				actionLog = append(actionLog, action)
				actMu.Unlock()
			}

			sess.HandleResult(&takov1.AgentTaskResult{
				TaskId: task.GetTaskId(),
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: resp,
				},
			})
		}
	}()

	// 3. Trigger 3 backups with retentionCount=2 -> oldest backup must be pruned from DB & S3!
	var backupIDs []string
	for i := 0; i < 3; i++ {
		trigBody, _ := json.Marshal(map[string]any{"configId": createdCfg.ID})
		wTrig := httptest.NewRecorder()
		reqTrig := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/trigger", bytes.NewReader(trigBody))
		reqTrig.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(wTrig, reqTrig)
		if wTrig.Code != http.StatusCreated {
			t.Fatalf("trigger %d failed: %d %s", i, wTrig.Code, wTrig.Body.String())
		}
		var bResp VolumeBackupResponse
		_ = json.Unmarshal(wTrig.Body.Bytes(), &bResp)
		if bResp.Status != "completed" || bResp.StorageSource != "s3" || bResp.SizeBytes != 17 {
			t.Fatalf("unexpected backup response %d: %+v", i, bResp)
		}
		backupIDs = append(backupIDs, bResp.ID)
	}

	// Verify only 2 backups remain in history (newest first) and 1 S3 delete occurred
	wHist := httptest.NewRecorder()
	router.ServeHTTP(wHist, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/volume-backups", nil))
	var history []VolumeBackupResponse
	_ = json.Unmarshal(wHist.Body.Bytes(), &history)
	if len(history) != 2 {
		t.Fatalf("expected 2 backups after retention pruning (retentionCount=2), got %d", len(history))
	}
	s3Mu.Lock()
	delCount := len(s3Deletes)
	s3Mu.Unlock()
	if delCount != 1 {
		t.Fatalf("expected 1 pruned S3 object deletion, got %d", delCount)
	}

	// 4. Restore latest backup -> verify exact sequence: stop -> volume-restore -> start
	actMu.Lock()
	actionLog = nil
	actMu.Unlock()

	latestID := history[0].ID
	wRestore := httptest.NewRecorder()
	router.ServeHTTP(wRestore, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/"+latestID+"/restore", nil))
	if wRestore.Code != http.StatusOK {
		t.Fatalf("expected 200 on volume restore, got %d: %s", wRestore.Code, wRestore.Body.String())
	}

	actMu.Lock()
	seq := append([]string(nil), actionLog...)
	gotChecksum := lastRestoreChecksum
	actMu.Unlock()

	if len(seq) != 3 || seq[0] != "stop" || seq[1] != "volume-restore" || seq[2] != "start" {
		t.Fatalf("expected exact restore sequence [stop volume-restore start], got %v", seq)
	}
	if gotChecksum != history[0].Checksum {
		t.Fatalf("expected expectedChecksum=%s passed to agent, got %s", history[0].Checksum, gotChecksum)
	}

	// 5. Delete remaining backup & config cleanly
	wDelBackup := httptest.NewRecorder()
	router.ServeHTTP(wDelBackup, httptest.NewRequest(http.MethodDelete, "/api/v1/services/"+srv.ID+"/volume-backups/"+latestID, nil))
	if wDelBackup.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting backup, got %d", wDelBackup.Code)
	}
	wDelCfg := httptest.NewRecorder()
	router.ServeHTTP(wDelCfg, httptest.NewRequest(http.MethodDelete, "/api/v1/services/"+srv.ID+"/volume-backups/configs/"+createdCfg.ID, nil))
	if wDelCfg.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting config, got %d", wDelCfg.Code)
	}
}
