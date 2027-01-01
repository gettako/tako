package docker

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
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

func makeDockerStdcopyFrame(streamType byte, payload []byte) []byte {
	var buf bytes.Buffer
	header := make([]byte, 8)
	header[0] = streamType
	binary.BigEndian.PutUint32(header[4:], uint32(len(payload)))
	buf.Write(header)
	buf.Write(payload)
	return buf.Bytes()
}

type mockDockerCreatePayload struct {
	Image        string               `json:"Image"`
	Cmd          []string             `json:"Cmd"`
	AttachStdin  bool                 `json:"AttachStdin"`
	AttachStdout bool                 `json:"AttachStdout"`
	AttachStderr bool                 `json:"AttachStderr"`
	OpenStdin    bool                 `json:"OpenStdin"`
	StdinOnce    bool                 `json:"StdinOnce"`
	Tty          bool                 `json:"Tty"`
	HostConfig   container.HostConfig `json:"HostConfig"`
}

func TestRunDockerVolumeArchive_StreamsOverAttachWithoutHostBindMount(t *testing.T) {
	sampleArchive, expectedHash := makeSampleTarGz(t, "streamed-from-helper-container-stdout")

	var mu sync.Mutex
	var created mockDockerCreatePayload
	var attachedBeforeStart bool
	var attachCalled bool
	startedCh := make(chan struct{}, 1)
	var uploadedBytes []byte

	s3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		uploadedBytes = b
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer s3Srv.Close()

	dockerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/images/") && strings.HasSuffix(r.URL.Path, "/json"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"sha256:alpine320"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/containers/create"):
			var req mockDockerCreatePayload
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			created = req
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"helper-archive-1"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/attach"):
			mu.Lock()
			attachCalled = true
			mu.Unlock()
			hj, ok := w.(http.Hijacker)
			if !ok {
				http.Error(w, "hijack unsupported", http.StatusInternalServerError)
				return
			}
			conn, rw, err := hj.Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.multiplexed-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			_ = rw.Flush()
			<-startedCh
			_, _ = conn.Write(makeDockerStdcopyFrame(1, sampleArchive))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/start"):
			mu.Lock()
			attachedBeforeStart = attachCalled
			mu.Unlock()
			select {
			case startedCh <- struct{}{}:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/wait"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"StatusCode":0}`))
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/containers/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer dockerSrv.Close()

	cli, err := client.NewClientWithOpts(
		client.WithHost(strings.Replace(dockerSrv.URL, "http://", "tcp://", 1)),
		client.WithVersion("1.45"),
	)
	if err != nil {
		t.Fatalf("new docker client: %v", err)
	}
	defer cli.Close()
	dc := &Client{cli: cli, prevMetrics: make(map[string]containerMetricSample)}

	res, err := ExecuteVolumeBackup(context.Background(), dc, VolumeBackupPayload{
		BackupID:        "vb-stream-1",
		VolumeType:      "volume",
		VolumeSource:    "feat-vol-data",
		VolumeTarget:    "/data",
		Filename:        "vol-feat-1.tar.gz",
		PresignedPutURL: s3Srv.URL + "/bucket/vol-feat-1.tar.gz?X-Amz-Signature=ok",
	})
	if err != nil {
		t.Fatalf("ExecuteVolumeBackup failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	wantBinds := []string{"feat-vol-data:/source:ro"}
	if !reflect.DeepEqual(created.HostConfig.Binds, wantBinds) {
		t.Fatalf("HostConfig.Binds = %v, want %v (must NOT bind-mount agent /tmp dir)", created.HostConfig.Binds, wantBinds)
	}
	wantCmd := []string{"tar", "-czf", "-", "-C", "/source", "."}
	if !reflect.DeepEqual(created.Cmd, wantCmd) {
		t.Fatalf("Cmd = %v, want %v", created.Cmd, wantCmd)
	}
	if !attachedBeforeStart {
		t.Fatalf("expected ContainerAttach to be called before ContainerStart")
	}
	if res.SizeBytes != int64(len(sampleArchive)) || res.Checksum != expectedHash || res.StorageSource != "s3" {
		t.Fatalf("unexpected backup result: %+v (want size=%d hash=%s)", res, len(sampleArchive), expectedHash)
	}
	if !bytes.Equal(uploadedBytes, sampleArchive) {
		t.Fatalf("uploaded S3 bytes mismatch: got %d bytes, want %d bytes", len(uploadedBytes), len(sampleArchive))
	}
}

func TestRunDockerVolumeArchive_NonZeroExitRemovesPartialAndReportsStderr(t *testing.T) {
	startedCh := make(chan struct{}, 1)
	dockerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/images/") && strings.HasSuffix(r.URL.Path, "/json"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"sha256:alpine320"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/containers/create"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"helper-archive-fail"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/attach"):
			hj := w.(http.Hijacker)
			conn, rw, err := hj.Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.multiplexed-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			_ = rw.Flush()
			<-startedCh
			_, _ = conn.Write(makeDockerStdcopyFrame(2, []byte("tar: /source: permission denied\n")))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/start"):
			select {
			case startedCh <- struct{}{}:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/wait"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"StatusCode":2}`))
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/containers/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer dockerSrv.Close()

	cli, err := client.NewClientWithOpts(
		client.WithHost(strings.Replace(dockerSrv.URL, "http://", "tcp://", 1)),
		client.WithVersion("1.45"),
	)
	if err != nil {
		t.Fatalf("new docker client: %v", err)
	}
	defer cli.Close()
	dc := &Client{cli: cli, prevMetrics: make(map[string]containerMetricSample)}

	archivePath := filepath.Join(t.TempDir(), "vol-fail.tar.gz")
	err = runDockerVolumeArchive(context.Background(), dc, "volume", "feat-vol-data", archivePath)
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected error containing stderr 'permission denied', got: %v", err)
	}
	if _, statErr := os.Stat(archivePath); !os.IsNotExist(statErr) {
		t.Fatalf("expected partial archive file %s to be removed on failure", archivePath)
	}
}

func TestRunDockerVolumeExtract_StreamsOverAttachWithoutHostBindMount(t *testing.T) {
	sampleArchive, expectedHash := makeSampleTarGz(t, "streamed-into-helper-container-stdin")

	var mu sync.Mutex
	var created mockDockerCreatePayload
	var receivedStdin []byte
	var attachedBeforeStart bool
	var attachCalled bool
	startedCh := make(chan struct{}, 1)

	s3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(sampleArchive)
	}))
	defer s3Srv.Close()

	dockerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/images/") && strings.HasSuffix(r.URL.Path, "/json"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"sha256:alpine320"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/containers/create"):
			var req mockDockerCreatePayload
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			created = req
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"helper-restore-1"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/attach"):
			mu.Lock()
			attachCalled = true
			mu.Unlock()
			hj := w.(http.Hijacker)
			conn, rw, err := hj.Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.multiplexed-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			_ = rw.Flush()
			<-startedCh
			b, _ := io.ReadAll(rw)
			mu.Lock()
			receivedStdin = b
			mu.Unlock()
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/start"):
			mu.Lock()
			attachedBeforeStart = attachCalled
			mu.Unlock()
			select {
			case startedCh <- struct{}{}:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/wait"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"StatusCode":0}`))
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/containers/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer dockerSrv.Close()

	cli, err := client.NewClientWithOpts(
		client.WithHost(strings.Replace(dockerSrv.URL, "http://", "tcp://", 1)),
		client.WithVersion("1.45"),
	)
	if err != nil {
		t.Fatalf("new docker client: %v", err)
	}
	defer cli.Close()
	dc := &Client{cli: cli, prevMetrics: make(map[string]containerMetricSample)}

	err = ExecuteVolumeRestore(context.Background(), dc, VolumeRestorePayload{
		BackupID:         "vb-stream-1",
		VolumeType:       "volume",
		VolumeSource:     "feat-vol-data",
		VolumeTarget:     "/data",
		Filename:         "vol-feat-1.tar.gz",
		PresignedGetURL:  s3Srv.URL + "/bucket/vol-feat-1.tar.gz?X-Amz-Signature=ok",
		ExpectedChecksum: expectedHash,
	})
	if err != nil {
		t.Fatalf("ExecuteVolumeRestore failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	wantBinds := []string{"feat-vol-data:/target"}
	if !reflect.DeepEqual(created.HostConfig.Binds, wantBinds) {
		t.Fatalf("HostConfig.Binds = %v, want %v (must NOT bind-mount /backup:ro)", created.HostConfig.Binds, wantBinds)
	}
	if !created.OpenStdin || !created.StdinOnce || !created.AttachStdin {
		t.Fatalf("expected OpenStdin/StdinOnce/AttachStdin=true, got %+v", created)
	}
	if !attachedBeforeStart {
		t.Fatalf("expected ContainerAttach to be called before ContainerStart")
	}
	if !bytes.Equal(receivedStdin, sampleArchive) {
		t.Fatalf("streamed stdin bytes mismatch: got %d bytes, want %d bytes", len(receivedStdin), len(sampleArchive))
	}
}

func TestResolveLocalVolumeBackupDir(t *testing.T) {
	if got := resolveLocalVolumeBackupDir("/custom/dir"); got != "/custom/dir" {
		t.Fatalf("explicit dir: got %q, want /custom/dir", got)
	}

	t.Setenv("TAKO_VOLUME_BACKUP_DIR", "/env/vol-backups")
	if got := resolveLocalVolumeBackupDir(""); got != "/env/vol-backups" {
		t.Fatalf("env dir: got %q, want /env/vol-backups", got)
	}
	t.Setenv("TAKO_VOLUME_BACKUP_DIR", "")

	origDataDir := localAgentDataDir
	t.Cleanup(func() { localAgentDataDir = origDataDir })

	existingDataDir := t.TempDir()
	localAgentDataDir = existingDataDir
	wantPersistent := filepath.Join(existingDataDir, "volume-backups")
	if got := resolveLocalVolumeBackupDir(""); got != wantPersistent {
		t.Fatalf("persistent data dir: got %q, want %q", got, wantPersistent)
	}

	localAgentDataDir = filepath.Join(t.TempDir(), "does-not-exist")
	if got := resolveLocalVolumeBackupDir(""); got != defaultLocalVolumeBackupDir {
		t.Fatalf("fallback dir: got %q, want %q", got, defaultLocalVolumeBackupDir)
	}
}

func TestExecuteVolumeRestore_LocalFallbackResolvesFromAgentDir(t *testing.T) {
	sampleArchive, expectedHash := makeSampleTarGz(t, "local-fallback-roundtrip")
	backupDir := t.TempDir()
	t.Setenv("TAKO_VOLUME_BACKUP_DIR", backupDir)

	origArchive := volumeArchiveRunner
	origExtract := volumeExtractRunner
	t.Cleanup(func() {
		volumeArchiveRunner = origArchive
		volumeExtractRunner = origExtract
	})

	volumeArchiveRunner = func(_ context.Context, _ *Client, _, _, archivePath string) error {
		return os.WriteFile(archivePath, sampleArchive, 0o600)
	}
	var extracted []byte
	volumeExtractRunner = func(_ context.Context, _ *Client, _, _, archivePath string) error {
		b, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		extracted = b
		return nil
	}

	res, err := ExecuteVolumeBackup(context.Background(), nil, VolumeBackupPayload{
		BackupID:     "vb-local-default",
		VolumeType:   "volume",
		VolumeSource: "feat-vol-data",
		VolumeTarget: "/data",
		Filename:     "vol-default.tar.gz",
	})
	if err != nil {
		t.Fatalf("ExecuteVolumeBackup failed: %v", err)
	}
	if res.LocalPath != filepath.Join(backupDir, "vol-default.tar.gz") {
		t.Fatalf("unexpected LocalPath %q", res.LocalPath)
	}

	// Restore with empty LocalPath should resolve from agent's local backup dir via Filename
	err = ExecuteVolumeRestore(context.Background(), nil, VolumeRestorePayload{
		BackupID:         "vb-local-default",
		VolumeType:       "volume",
		VolumeSource:     "feat-vol-data",
		VolumeTarget:     "/data",
		Filename:         "vol-default.tar.gz",
		ExpectedChecksum: expectedHash,
	})
	if err != nil {
		t.Fatalf("ExecuteVolumeRestore with default local dir failed: %v", err)
	}
	if !bytes.Equal(extracted, sampleArchive) {
		t.Fatalf("extracted bytes mismatch")
	}
}

// #685: the master deletes the files that its plans no longer keep.
func TestDeleteVolumeBackup(t *testing.T) {
	const name = "vol-web-app-20261220-030000-a1b2c3.tar.gz"
	dir := t.TempDir()
	t.Setenv("TAKO_VOLUME_BACKUP_DIR", dir)
	files := []string{name, "vol-web-app-20261221-030000-a1b2c3.tar.gz", "mine.tar.gz", "vol-mine.tar.gz"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(filepath.Dir(dir), name)
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{"", "mine.tar.gz", "vol-mine.tar.gz", "../" + name, outside, name + "/..", "vol-*-20261220-030000-a1b2c3.tar.gz"} {
		if err := DeleteVolumeBackup(VolumeBackupDeletePayload{Filename: bad}); err == nil {
			t.Errorf("%q is not the name of a backup of Tako", bad)
		}
	}
	for range 2 { // a file that is already gone is fine
		if err := DeleteVolumeBackup(VolumeBackupDeletePayload{Filename: name}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("a file outside of the folder is gone: %v", err)
	}
	for i, f := range files {
		if _, err := os.Stat(filepath.Join(dir, f)); (err == nil) != (i > 0) {
			t.Errorf("%s: %v", f, err)
		}
	}
}
