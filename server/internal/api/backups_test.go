package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func TestClusterBackupsFeature(t *testing.T) {
	// Configure isolated backup directory for test
	tempDir := t.TempDir()
	t.Setenv("TAKO_BACKUP_DIR", tempDir)

	database, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer database.Close()

	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(database, bus, "test-master-token")
	router := newTestRouter(t, database, orch)

	ctx := context.Background()

	// 1. Initially snapshots list is empty
	t.Run("ListSnapshots_Initial_Empty", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/backups/snapshots", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
		}
		var list []ClusterBackupSnapshot
		if err := json.NewDecoder(w.Body).Decode(&list); err != nil {
			t.Fatalf("failed to decode json: %v", err)
		}
		if len(list) != 0 {
			t.Fatalf("expected 0 snapshots, got %d", len(list))
		}
	})

	// 2. Unauthenticated snapshot attempt is rejected
	t.Run("CreateSnapshot_Unauthenticated_Rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/backups/snapshot", nil)
		req.Header.Set("X-No-Auth", "true")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d", w.Code)
		}
	})

	var snap1 ClusterBackupSnapshot

	// 3. Create snapshot 1 (initial state with admin user)
	t.Run("CreateSnapshot_Success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/backups/snapshot", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
		}

		var resp struct {
			OK             bool                  `json:"ok"`
			SnapshotSizeMb float64               `json:"snapshotSizeMb"`
			DurationMs     int64                 `json:"durationMs"`
			Snapshot       ClusterBackupSnapshot `json:"snapshot"`
		}
		if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode snapshot response: %v", err)
		}

		if !resp.OK {
			t.Errorf("expected ok=true")
		}
		if resp.Snapshot.ID == "" || resp.Snapshot.Filename == "" {
			t.Errorf("expected valid snapshot ID and filename, got %+v", resp.Snapshot)
		}
		if resp.Snapshot.Status != "completed" {
			t.Errorf("expected status completed, got %s", resp.Snapshot.Status)
		}
		if len(resp.Snapshot.Checksum) < 10 {
			t.Errorf("expected valid sha256 checksum, got %s", resp.Snapshot.Checksum)
		}

		// Verify archive exists on disk
		archivePath := filepath.Join(tempDir, resp.Snapshot.Filename)
		if fi, err := os.Stat(archivePath); err != nil || fi.Size() == 0 {
			t.Fatalf("snapshot archive not found or empty at %s", archivePath)
		}

		snap1 = resp.Snapshot
	})

	// 4. Verify snapshot is now listed
	t.Run("ListSnapshots_Contains_Snapshot", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/backups/snapshots", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", w.Code)
		}
		var list []ClusterBackupSnapshot
		if err := json.NewDecoder(w.Body).Decode(&list); err != nil {
			t.Fatalf("failed to decode list: %v", err)
		}
		if len(list) != 1 || list[0].ID != snap1.ID {
			t.Fatalf("expected 1 snapshot matching %s, got %+v", snap1.ID, list)
		}
	})

	// 5. Test state modification & restore
	t.Run("Create_Data_Snapshot_And_Restore", func(t *testing.T) {
		// Insert a project into the DB
		proj, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
			ID:          "proj-backup-test",
			Name:        "Backup Test Project",
			Description: "Project created for backup testing",
		})
		if err != nil {
			t.Fatalf("CreateProject failed: %v", err)
		}

		// Create Snapshot 2 with this project present
		reqSnap2 := httptest.NewRequest(http.MethodPost, "/api/v1/backups/snapshot", nil)
		wSnap2 := httptest.NewRecorder()
		router.ServeHTTP(wSnap2, reqSnap2)
		if wSnap2.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for snapshot 2, got %d: %s", wSnap2.Code, wSnap2.Body.String())
		}
		var resp2 struct {
			Snapshot ClusterBackupSnapshot `json:"snapshot"`
		}
		_ = json.NewDecoder(wSnap2.Body).Decode(&resp2)
		snap2ID := resp2.Snapshot.ID

		// Now delete the project to simulate accidental data loss
		_ = orch.Queries().DeleteProject(ctx, proj.ID)
		_, errCheck := orch.Queries().GetProjectByID(ctx, proj.ID)
		if errCheck == nil {
			t.Fatalf("expected project to be deleted")
		}

		// Restore from Snapshot 2
		restoreBody, _ := json.Marshal(map[string]string{
			"snapshotId": snap2ID,
		})
		reqRestore := httptest.NewRequest(http.MethodPost, "/api/v1/backups/restore", bytes.NewReader(restoreBody))
		reqRestore.Header.Set("Content-Type", "application/json")
		wRestore := httptest.NewRecorder()
		router.ServeHTTP(wRestore, reqRestore)

		if wRestore.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for restore, got %d: %s", wRestore.Code, wRestore.Body.String())
		}

		var restoreResp struct {
			OK      bool   `json:"ok"`
			Message string `json:"message"`
		}
		if err := json.NewDecoder(wRestore.Body).Decode(&restoreResp); err != nil {
			t.Fatalf("failed to decode restore response: %v", err)
		}
		if !restoreResp.OK {
			t.Errorf("expected restore ok=true")
		}

		// Verify project has been restored back into DB!
		restoredProj, errRestored := orch.Queries().GetProjectByID(ctx, proj.ID)
		if errRestored != nil {
			t.Fatalf("project was not restored: %v", errRestored)
		}
		if restoredProj.Name != "Backup Test Project" {
			t.Errorf("expected project name 'Backup Test Project', got '%s'", restoredProj.Name)
		}
	})

	// 6. Restore with invalid or empty ID
	t.Run("Restore_Validation_Errors", func(t *testing.T) {
		// A restore replaces the users, and with them every login: sign in again.
		orch.RegisterUserSession("test-admin-token-usr_admin", db.User{ID: "usr_admin", Role: "admin"})

		// Empty body
		reqEmpty := httptest.NewRequest(http.MethodPost, "/api/v1/backups/restore", bytes.NewReader([]byte("{}")))
		reqEmpty.Header.Set("Content-Type", "application/json")
		wEmpty := httptest.NewRecorder()
		router.ServeHTTP(wEmpty, reqEmpty)
		if wEmpty.Code != http.StatusBadRequest {
			t.Errorf("expected 400 Bad Request for empty snapshotId, got %d", wEmpty.Code)
		}

		// Non-existent ID
		reqNonExistent := httptest.NewRequest(http.MethodPost, "/api/v1/backups/restore", bytes.NewReader([]byte(`{"snapshotId":"snap-non-existent"}`)))
		reqNonExistent.Header.Set("Content-Type", "application/json")
		wNonExistent := httptest.NewRecorder()
		router.ServeHTTP(wNonExistent, reqNonExistent)
		if wNonExistent.Code != http.StatusInternalServerError {
			t.Errorf("expected 500 for missing snapshot, got %d", wNonExistent.Code)
		}
	})
}

func buildLegacySchemaSnapshotArchive(t *testing.T, workDir string) (string, []byte) {
	t.Helper()
	legacyDBPath := filepath.Join(workDir, "legacy.db")
	legacyDB, err := store.OpenDB(legacyDBPath)
	if err != nil {
		t.Fatalf("open legacy db failed: %v", err)
	}

	// Execute only migrations 00001 and 00002 to reproduce a 42-column services table
	// (no volumes, no port_mappings), older deployments table (no config_snapshot, no trigger),
	// and no enrollment_tokens table.
	migDir := filepath.Join("..", "store", "migrations_legacy")
	for _, migFile := range []string{"00001_initial_schema.sql", "00002_core_features.sql"} {
		raw, err := os.ReadFile(filepath.Join(migDir, migFile))
		if err != nil {
			_ = legacyDB.Close()
			t.Fatalf("read migration %s failed: %v", migFile, err)
		}
		sqlText := string(raw)
		if idx := strings.Index(sqlText, "-- +goose Down"); idx != -1 {
			sqlText = sqlText[:idx]
		}
		if _, err := legacyDB.Exec(sqlText); err != nil {
			_ = legacyDB.Close()
			t.Fatalf("exec migration %s failed: %v", migFile, err)
		}
	}

	// Seed legacy rows
	_, err = legacyDB.Exec(`
		INSERT INTO users (id, email, name, password_hash, role) VALUES ('usr-legacy', 'legacy@example.com', 'Legacy Admin', 'hash', 'admin');
		INSERT INTO projects (id, name, slug, description, environment, status, tags) VALUES ('prj-legacy', 'Legacy Project', 'legacy-project', 'From old schema', 'production', 'healthy', '[]');
		INSERT INTO nodes (id, name, ip_address, public_ip, role, status) VALUES ('node-legacy', 'legacy-node', '10.0.0.10', '203.0.113.10', 'leader', 'online');
		INSERT INTO services (id, project_id, node_id, name, slug, type, status, image, ports, replicas) VALUES ('srv-legacy', 'prj-legacy', 'node-legacy', 'Legacy App', 'legacy-app', 'app', 'healthy', 'nginx:alpine', '[80]', 1);
		INSERT INTO deployments (id, service_id, commit_hash, commit_message, branch, author, status, url, steps, logs, duration_ms) VALUES ('dep-legacy', 'srv-legacy', 'abcdef12', 'legacy deploy', 'main', 'admin', 'live', 'http://legacy.example.com', '[]', 'ok', 1200);
	`)
	if err != nil {
		_ = legacyDB.Close()
		t.Fatalf("seed legacy db failed: %v", err)
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("close legacy db failed: %v", err)
	}

	// Archive legacy.db as tako.db inside a .tar.gz buffer
	dbBytes, err := os.ReadFile(legacyDBPath)
	if err != nil {
		t.Fatalf("read legacy db failed: %v", err)
	}

	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	hdr := &tar.Header{
		Name:    "tako.db",
		Mode:    0o600,
		Size:    int64(len(dbBytes)),
		ModTime: time.Now().UTC(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("tar write header failed: %v", err)
	}
	if _, err := io.Copy(tw, bytes.NewReader(dbBytes)); err != nil {
		t.Fatalf("tar write body failed: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close failed: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzip close failed: %v", err)
	}

	return "tako-cluster-snapshot-2026-01-01-000000.tar.gz", buf.Bytes()
}

func TestExecuteRestore_OlderSchemaSnapshotLocalAndS3(t *testing.T) {
	ctx := context.Background()
	archiveFilename, archiveBytes := buildLegacySchemaSnapshotArchive(t, t.TempDir())

	verifyRestoredState := func(t *testing.T, orch *orchestrator.Orchestrator) {
		t.Helper()
		srv, err := orch.Queries().GetServiceByID(ctx, "srv-legacy")
		if err != nil {
			t.Fatalf("expected restored legacy service, got err: %v", err)
		}
		if srv.Name != "Legacy App" {
			t.Errorf("expected service name 'Legacy App', got %q", srv.Name)
		}
		if srv.Volumes != "[]" {
			t.Errorf("expected new column volumes to get default '[]', got %q", srv.Volumes)
		}
		if srv.PortMappings != "[]" {
			t.Errorf("expected new column port_mappings to get default '[]', got %q", srv.PortMappings)
		}

		var snapCol, trigCol string
		if err := orch.DB().QueryRowContext(ctx, "SELECT config_snapshot, trigger FROM deployments WHERE id = 'dep-legacy'").Scan(&snapCol, &trigCol); err != nil {
			t.Fatalf("expected restored legacy deployment, got err: %v", err)
		}
		if snapCol != "" || trigCol != "manual" {
			t.Errorf("expected deployment defaults config_snapshot='' trigger='manual', got %q / %q", snapCol, trigCol)
		}
	}

	t.Run("Local_OlderSchema_Restore", func(t *testing.T) {
		backupDir := t.TempDir()
		t.Setenv("TAKO_BACKUP_DIR", backupDir)

		database, err := store.OpenDB(filepath.Join(backupDir, "main.db"))
		if err != nil {
			t.Fatalf("OpenDB failed: %v", err)
		}
		defer database.Close()
		if err := storetest.Migrate(database); err != nil {
			t.Fatalf("Migrate failed: %v", err)
		}

		orch := orchestrator.New(database, events.NewBus(), "test-secret")
		if err := os.WriteFile(filepath.Join(backupDir, archiveFilename), archiveBytes, 0o600); err != nil {
			t.Fatalf("write archive failed: %v", err)
		}

		catalog, _ := json.Marshal([]ClusterBackupSnapshot{
			{
				ID:        "snap-legacy-local",
				Filename:  archiveFilename,
				SizeBytes: int64(len(archiveBytes)),
				Status:    "completed",
				CreatedAt: "2026-01-01T00:00:00Z",
			},
		})
		_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
			Key:   "cluster_backup_snapshots",
			Value: string(catalog),
		})

		if _, err := ExecuteRestore(ctx, orch, "snap-legacy-local"); err != nil {
			t.Fatalf("ExecuteRestore failed on older schema snapshot: %v", err)
		}

		verifyRestoredState(t, orch)
	})

	t.Run("S3_OlderSchema_Restore", func(t *testing.T) {
		mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == "/legacy-bucket" && r.URL.Query().Get("list-type") == "2" {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>legacy-bucket</Name>
  <Contents>
    <Key>%s</Key>
    <LastModified>2026-01-01T00:00:00Z</LastModified>
    <ETag>"etag-legacy"</ETag>
    <Size>%d</Size>
  </Contents>
</ListBucketResult>`, archiveFilename, len(archiveBytes))
				return
			}
			if r.Method == http.MethodGet && r.URL.Path == "/legacy-bucket/"+archiveFilename {
				w.Header().Set("Content-Type", "application/gzip")
				_, _ = w.Write(archiveBytes)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer mockS3.Close()

		backupDir := t.TempDir()
		t.Setenv("TAKO_BACKUP_DIR", backupDir)

		database, err := store.OpenDB(filepath.Join(backupDir, "fresh-s3.db"))
		if err != nil {
			t.Fatalf("OpenDB failed: %v", err)
		}
		defer database.Close()
		if err := storetest.Migrate(database); err != nil {
			t.Fatalf("Migrate failed: %v", err)
		}

		orch := orchestrator.New(database, events.NewBus(), "test-secret")
		router := newTestRouter(t, database, orch)

		s3Payload, _ := json.Marshal(map[string]any{
			"value": []map[string]any{
				{
					"id":              "s3-legacy",
					"name":            "Legacy R2",
					"endpoint":        mockS3.URL,
					"region":          "auto",
					"bucket":          "legacy-bucket",
					"accessKeyId":     "AKIA-LEGACY",
					"secretAccessKey": "SECRET-LEGACY",
					"isDefault":       true,
				},
			},
		})
		reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/settings/s3_buckets", bytes.NewReader(s3Payload))
		reqPut.Header.Set("Content-Type", "application/json")
		wPut := httptest.NewRecorder()
		router.ServeHTTP(wPut, reqPut)
		if wPut.Code != http.StatusOK {
			t.Fatalf("save s3_buckets failed: %d %s", wPut.Code, wPut.Body.String())
		}

		// List remote snapshot
		reqList := httptest.NewRequest(http.MethodGet, "/api/v1/backups/snapshots", nil)
		wList := httptest.NewRecorder()
		router.ServeHTTP(wList, reqList)
		var snaps []ClusterBackupSnapshot
		_ = json.NewDecoder(wList.Body).Decode(&snaps)
		if len(snaps) != 1 {
			t.Fatalf("expected 1 remote snapshot, got %+v", snaps)
		}

		// Restore remote older-schema snapshot via HTTP endpoint
		restoreBody, _ := json.Marshal(map[string]string{"snapshotId": snaps[0].ID})
		reqRestore := httptest.NewRequest(http.MethodPost, "/api/v1/backups/restore", bytes.NewReader(restoreBody))
		reqRestore.Header.Set("Content-Type", "application/json")
		wRestore := httptest.NewRecorder()
		router.ServeHTTP(wRestore, reqRestore)
		if wRestore.Code != http.StatusOK {
			t.Fatalf("expected 200 OK restoring older S3 snapshot, got %d: %s", wRestore.Code, wRestore.Body.String())
		}

		verifyRestoredState(t, orch)
	})
}
