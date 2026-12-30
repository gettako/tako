package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func TestS3SnapshotListingAndRemoteRestore(t *testing.T) {
	// Step 1: Create a real snapshot archive from a source DB containing a project.
	srcBackupDir := t.TempDir()
	t.Setenv("TAKO_BACKUP_DIR", srcBackupDir)

	srcDB, err := store.OpenDB(filepath.Join(srcBackupDir, "source.db"))
	if err != nil {
		t.Fatalf("source OpenDB failed: %v", err)
	}
	defer srcDB.Close()
	if err := storetest.Migrate(srcDB); err != nil {
		t.Fatalf("source Migrate failed: %v", err)
	}
	srcOrch := orchestrator.New(srcDB, events.NewBus(), "src-secret")
	ctx := context.Background()

	_, err = srcOrch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-from-s3",
		Name:        "Restored From S3 Project",
		Description: "Exists only in remote S3 snapshot",
	})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}

	srcSnap, err := ExecuteSnapshot(ctx, srcOrch)
	if err != nil {
		t.Fatalf("ExecuteSnapshot failed: %v", err)
	}
	archiveBytes, err := os.ReadFile(filepath.Join(srcBackupDir, srcSnap.Filename))
	if err != nil {
		t.Fatalf("ReadFile archive failed: %v", err)
	}

	// Step 2: Start mock S3 server serving ListObjectsV2 and GetObject.
	var listCalls atomic.Int32
	var getCalls atomic.Int32
	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("missing sigv4 auth"))
			return
		}

		// ListObjectsV2: GET /tako-backups?list-type=2
		if r.Method == http.MethodGet && r.URL.Path == "/tako-backups" && r.URL.Query().Get("list-type") == "2" {
			listCalls.Add(1)
			w.Header().Set("Content-Type", "application/xml")
			xmlBody := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>tako-backups</Name>
  <KeyCount>2</KeyCount>
  <Contents>
    <Key>%s</Key>
    <LastModified>%s</LastModified>
    <ETag>"abc123etag"</ETag>
    <Size>%d</Size>
  </Contents>
  <Contents>
    <Key>notes.txt</Key>
    <LastModified>%s</LastModified>
    <ETag>"ignored"</ETag>
    <Size>42</Size>
  </Contents>
</ListBucketResult>`, srcSnap.Filename, srcSnap.CreatedAt, len(archiveBytes), srcSnap.CreatedAt)
			_, _ = w.Write([]byte(xmlBody))
			return
		}

		// GetObject: GET /tako-backups/<filename>
		if r.Method == http.MethodGet && r.URL.Path == "/tako-backups/"+srcSnap.Filename {
			getCalls.Add(1)
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(archiveBytes)
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockS3.Close()

	// Step 3: Fresh control-plane install with empty backupDir and empty snapshot catalog,
	// pointed at the mock S3 bucket.
	freshBackupDir := t.TempDir()
	t.Setenv("TAKO_BACKUP_DIR", freshBackupDir)

	freshDB, err := store.OpenDB(filepath.Join(freshBackupDir, "fresh.db"))
	if err != nil {
		t.Fatalf("fresh OpenDB failed: %v", err)
	}
	defer freshDB.Close()
	if err := storetest.Migrate(freshDB); err != nil {
		t.Fatalf("fresh Migrate failed: %v", err)
	}

	freshOrch := orchestrator.New(freshDB, events.NewBus(), "fresh-secret")
	router := newTestRouter(t, freshDB, freshOrch)

	// Configure S3 bucket via settings API (encrypted at rest!)
	s3Payload, _ := json.Marshal(map[string]any{
		"value": []map[string]any{
			{
				"id":              "s3-remote",
				"name":            "Remote R2",
				"endpoint":        mockS3.URL,
				"region":          "auto",
				"bucket":          "tako-backups",
				"accessKeyId":     "AKIA-MOCK-KEY",
				"secretAccessKey": "SECRET-MOCK-KEY",
				"isDefault":       true,
			},
		},
	})
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/settings/s3_buckets", bytes.NewReader(s3Payload))
	reqPut.Header.Set("Content-Type", "application/json")
	wPut := httptest.NewRecorder()
	router.ServeHTTP(wPut, reqPut)
	if wPut.Code != http.StatusOK {
		t.Fatalf("failed to save s3_buckets: %d %s", wPut.Code, wPut.Body.String())
	}

	// 1. GET /api/v1/backups/snapshots discovers remote snapshot from S3
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/backups/snapshots", nil)
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 OK listing snapshots, got %d: %s", wList.Code, wList.Body.String())
	}

	var listed []ClusterBackupSnapshot
	if err := json.NewDecoder(wList.Body).Decode(&listed); err != nil {
		t.Fatalf("decode snapshots failed: %v", err)
	}
	if listCalls.Load() == 0 {
		t.Fatalf("expected mock S3 ListObjectsV2 to be called")
	}
	if len(listed) != 1 {
		t.Fatalf("expected 1 remote .tar.gz snapshot (non-archive ignored), got %d: %+v", len(listed), listed)
	}
	if listed[0].Filename != srcSnap.Filename {
		t.Errorf("expected filename %q, got %q", srcSnap.Filename, listed[0].Filename)
	}

	// Ensure archive does NOT exist locally before restore
	localArchivePath := filepath.Join(freshBackupDir, srcSnap.Filename)
	if _, err := os.Stat(localArchivePath); !os.IsNotExist(err) {
		t.Fatalf("expected local archive to be absent before restore")
	}

	// 2. POST /api/v1/backups/restore downloads missing archive from S3 and restores DB state
	restorePayload, _ := json.Marshal(map[string]string{
		"snapshotId": listed[0].ID,
	})
	reqRestore := httptest.NewRequest(http.MethodPost, "/api/v1/backups/restore", bytes.NewReader(restorePayload))
	reqRestore.Header.Set("Content-Type", "application/json")
	wRestore := httptest.NewRecorder()
	router.ServeHTTP(wRestore, reqRestore)
	if wRestore.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for remote S3 restore, got %d: %s", wRestore.Code, wRestore.Body.String())
	}
	if getCalls.Load() == 0 {
		t.Fatalf("expected mock S3 GetObject to be called during restore")
	}

	// Verify project from remote snapshot is now restored in freshDB
	restoredProj, err := freshOrch.Queries().GetProjectByID(ctx, "proj-from-s3")
	if err != nil {
		t.Fatalf("expected project from S3 snapshot to be restored, got err: %v", err)
	}
	if restoredProj.Name != "Restored From S3 Project" {
		t.Errorf("expected restored project name 'Restored From S3 Project', got %q", restoredProj.Name)
	}

	// 3. Path traversal validation rejects malicious filenames
	t.Run("RejectsPathTraversal", func(t *testing.T) {
		badNames := []string{
			"../evil.tar.gz",
			"../../etc/passwd",
			"subdir/snap.tar.gz",
			`..\evil.tar.gz`,
			"",
		}
		for _, bad := range badNames {
			if isSafeSnapshotFilename(bad) {
				t.Errorf("expected isSafeSnapshotFilename(%q) == false", bad)
			}
		}
		if !isSafeSnapshotFilename("tako-cluster-snapshot-2026-01-01-000000.tar.gz") {
			t.Errorf("expected valid snapshot filename to pass isSafeSnapshotFilename")
		}
	})
}
