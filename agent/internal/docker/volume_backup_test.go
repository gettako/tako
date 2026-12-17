package docker

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestValidateVolumeBackupSource(t *testing.T) {
	valid := []struct {
		vType  string
		source string
	}{
		{"volume", "vaultwarden_data"},
		{"volume", "tako-vol.db-1"},
		{"bind", "/var/lib/tako/data/app1"},
		{"bind", "/srv/uploads"},
		{"bind", "/opt/myapp/storage"},
	}
	for _, tc := range valid {
		if _, err := ValidateVolumeBackupSource(tc.vType, tc.source); err != nil {
			t.Errorf("expected valid (%s, %s), got error: %v", tc.vType, tc.source, err)
		}
	}

	invalid := []struct {
		vType  string
		source string
	}{
		{"invalid", "myvol"},
		{"volume", ""},
		{"volume", "../escape"},
		{"volume", "/abs/not/volume"},
		{"volume", "bad:name"},
		{"bind", "relative/path"},
		{"bind", "/srv/../etc/passwd"},
		{"bind", "/"},
		{"bind", "/etc"},
		{"bind", "/etc/shadow"},
		{"bind", "/proc"},
		{"bind", "/proc/1"},
		{"bind", "/sys"},
		{"bind", "/dev"},
		{"bind", "/var/run/docker.sock"},
		{"bind", "/run/docker.sock"},
	}
	for _, tc := range invalid {
		if _, err := ValidateVolumeBackupSource(tc.vType, tc.source); err == nil {
			t.Errorf("expected error for invalid (%s, %s), got nil", tc.vType, tc.source)
		}
	}
}

func makeSampleTarGz(t *testing.T, content string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: "data.txt", Mode: 0o644, Size: int64(len(content))}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("write tar header: %v", err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatalf("write tar body: %v", err)
	}
	_ = tw.Close()
	_ = gz.Close()
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

func TestExecuteVolumeBackupAndRestoreWithPresignedURLsAndChecksum(t *testing.T) {
	sampleArchive, expectedHash := makeSampleTarGz(t, "hello-volume-backup-payload")

	var mu sync.Mutex
	var uploadedBytes []byte
	var putCount, getCount int

	s3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			uploadedBytes = body
			putCount++
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			mu.Lock()
			data := append([]byte(nil), uploadedBytes...)
			getCount++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/gzip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer s3Srv.Close()

	// Mock docker archive/extract hooks so test runs without requiring a live Docker daemon
	origArchive := volumeArchiveRunner
	origExtract := volumeExtractRunner
	t.Cleanup(func() {
		volumeArchiveRunner = origArchive
		volumeExtractRunner = origExtract
	})

	volumeArchiveRunner = func(_ context.Context, _ *Client, volumeType, source, archivePath string) error {
		if volumeType != "volume" || source != "app_data_vol" {
			t.Fatalf("unexpected archive args: type=%s source=%s", volumeType, source)
		}
		return os.WriteFile(archivePath, sampleArchive, 0o600)
	}

	var restoredArchiveBytes []byte
	volumeExtractRunner = func(_ context.Context, _ *Client, volumeType, source, archivePath string) error {
		if volumeType != "volume" || source != "app_data_vol" {
			t.Fatalf("unexpected extract args: type=%s source=%s", volumeType, source)
		}
		b, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		restoredArchiveBytes = b
		return nil
	}

	// 1. Backup to presigned PUT URL
	res, err := ExecuteVolumeBackup(context.Background(), nil, VolumeBackupPayload{
		BackupID:        "vb-1",
		VolumeType:      "volume",
		VolumeSource:    "app_data_vol",
		VolumeTarget:    "/data",
		Filename:        "vol-app-1.tar.gz",
		PresignedPutURL: s3Srv.URL + "/bucket/vol-app-1.tar.gz?X-Amz-Signature=abc",
	})
	if err != nil {
		t.Fatalf("ExecuteVolumeBackup failed: %v", err)
	}
	if res.StorageSource != "s3" || res.SizeBytes != int64(len(sampleArchive)) || res.Checksum != expectedHash {
		t.Fatalf("unexpected backup result: %+v (want size=%d hash=%s)", res, len(sampleArchive), expectedHash)
	}
	if putCount != 1 || !bytes.Equal(uploadedBytes, sampleArchive) {
		t.Fatalf("expected 1 PUT upload matching archive bytes, got putCount=%d", putCount)
	}

	// 2. Restore with wrong expectedChecksum must fail BEFORE touching volume
	errBadHash := ExecuteVolumeRestore(context.Background(), nil, VolumeRestorePayload{
		BackupID:         "vb-1",
		VolumeType:       "volume",
		VolumeSource:     "app_data_vol",
		VolumeTarget:     "/data",
		Filename:         "vol-app-1.tar.gz",
		PresignedGetURL:  s3Srv.URL + "/bucket/vol-app-1.tar.gz?X-Amz-Signature=def",
		ExpectedChecksum: "0000000000000000000000000000000000000000000000000000000000000000",
	})
	if errBadHash == nil || !strings.Contains(strings.ToLower(errBadHash.Error()), "checksum") {
		t.Fatalf("expected checksum mismatch error, got %v", errBadHash)
	}
	if len(restoredArchiveBytes) != 0 {
		t.Fatalf("extract must not run when checksum verification fails")
	}

	// 3. Restore with valid expectedChecksum succeeds
	errOK := ExecuteVolumeRestore(context.Background(), nil, VolumeRestorePayload{
		BackupID:         "vb-1",
		VolumeType:       "volume",
		VolumeSource:     "app_data_vol",
		VolumeTarget:     "/data",
		Filename:         "vol-app-1.tar.gz",
		PresignedGetURL:  s3Srv.URL + "/bucket/vol-app-1.tar.gz?X-Amz-Signature=def",
		ExpectedChecksum: expectedHash,
	})
	if errOK != nil {
		t.Fatalf("ExecuteVolumeRestore with matching checksum failed: %v", errOK)
	}
	if getCount != 2 || !bytes.Equal(restoredArchiveBytes, sampleArchive) {
		t.Fatalf("expected extract to receive exact downloaded archive bytes")
	}

	// 4. Local fallback when PresignedPutURL is empty
	localDir := filepath.Join(t.TempDir(), "local-vol-backups")
	localRes, err := ExecuteVolumeBackup(context.Background(), nil, VolumeBackupPayload{
		BackupID:     "vb-local",
		VolumeType:   "volume",
		VolumeSource: "app_data_vol",
		VolumeTarget: "/data",
		Filename:     "vol-local.tar.gz",
		LocalDir:     localDir,
	})
	if err != nil {
		t.Fatalf("local fallback backup failed: %v", err)
	}
	if localRes.StorageSource != "local" || localRes.Checksum != expectedHash {
		t.Fatalf("unexpected local backup result: %+v", localRes)
	}
	if _, err := os.Stat(filepath.Join(localDir, "vol-local.tar.gz")); err != nil {
		t.Fatalf("expected local archive file to exist: %v", err)
	}
}
