package docker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/pkg/stdcopy"
)

const (
	// VolumeBackupActionPrefix identifies a JSON-encoded volume backup ContainerAction from master.
	VolumeBackupActionPrefix = "volume-backup:"
	// VolumeBackupDeleteActionPrefix identifies a JSON-encoded VolumeBackupDeletePayload from master.
	VolumeBackupDeleteActionPrefix = "volume-backup-delete:"
	// VolumeRestoreActionPrefix identifies a JSON-encoded volume restore ContainerAction from master.
	VolumeRestoreActionPrefix = "volume-restore:"

	defaultLocalVolumeBackupDir = "/var/lib/tako/volume-backups"
)

// VolumeBackupPayload is serialized by master after VolumeBackupActionPrefix.
type VolumeBackupPayload struct {
	BackupID        string `json:"backupId"`
	VolumeType      string `json:"volumeType"`
	VolumeSource    string `json:"volumeSource"`
	VolumeTarget    string `json:"volumeTarget"`
	Filename        string `json:"filename"`
	PresignedPutURL string `json:"presignedPutUrl,omitempty"`
	LocalDir        string `json:"localDir,omitempty"`
}

// VolumeBackupResult is returned as JSON inside ContainerActionResponse.Message.
type VolumeBackupResult struct {
	SizeBytes     int64  `json:"sizeBytes"`
	Checksum      string `json:"checksum"`
	StorageSource string `json:"storageSource"`
	LocalPath     string `json:"localPath,omitempty"`
}

// VolumeBackupDeletePayload is serialized by master after VolumeBackupDeleteActionPrefix.
type VolumeBackupDeletePayload struct {
	Filename string `json:"filename"`
	LocalDir string `json:"localDir,omitempty"`
}

// VolumeRestorePayload is serialized by master after VolumeRestoreActionPrefix.
type VolumeRestorePayload struct {
	BackupID         string `json:"backupId"`
	VolumeType       string `json:"volumeType"`
	VolumeSource     string `json:"volumeSource"`
	VolumeTarget     string `json:"volumeTarget"`
	Filename         string `json:"filename"`
	PresignedGetURL  string `json:"presignedGetUrl,omitempty"`
	LocalPath        string `json:"localPath,omitempty"`
	ExpectedChecksum string `json:"expectedChecksum,omitempty"`
}

var (
	safeVolumeNameRe     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	safeBackupFilenameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*\.tar\.gz$`)

	// The name that the master gives to a backup, so that no other file in the folder is ever deleted.
	takoBackupFilenameRe = regexp.MustCompile(`^vol-[a-zA-Z0-9._-]+-\d{8}-\d{6}-[0-9a-f]{6}\.tar\.gz$`)

	blockedBindExactPaths = map[string]bool{
		"/":                    true,
		"/var/run/docker.sock": true,
		"/run/docker.sock":     true,
	}
	blockedBindPrefixPaths = []string{
		"/etc",
		"/proc",
		"/sys",
		"/dev",
		"/boot",
		"/root",
		"/bin",
		"/sbin",
		"/usr",
		"/lib",
		"/lib64",
	}
)

// ValidateVolumeBackupSource strictly validates volumeType ("volume" or "bind") and source,
// blocking path traversal and dangerous host system paths.
func ValidateVolumeBackupSource(volumeType, source string) (string, error) {
	vType := strings.ToLower(strings.TrimSpace(volumeType))
	if vType == "" {
		vType = "volume"
	}
	if vType != "volume" && vType != "bind" {
		return "", fmt.Errorf("invalid volumeType %q: must be 'volume' or 'bind'", volumeType)
	}

	src := strings.TrimSpace(source)
	if src == "" {
		return "", fmt.Errorf("volumeSource is required")
	}
	if strings.Contains(src, "..") || strings.ContainsAny(src, ":\x00\n\r") {
		return "", fmt.Errorf("unsafe volumeSource %q: path traversal or invalid characters not allowed", source)
	}

	if vType == "volume" {
		if !safeVolumeNameRe.MatchString(src) {
			return "", fmt.Errorf("invalid named volume %q", source)
		}
		return src, nil
	}

	if !strings.HasPrefix(src, "/") {
		return "", fmt.Errorf("bind volumeSource %q must be an absolute path", source)
	}
	cleaned := filepath.Clean(src)
	if blockedBindExactPaths[cleaned] {
		return "", fmt.Errorf("bind volumeSource %q targets a protected system path", cleaned)
	}
	for _, prefix := range blockedBindPrefixPaths {
		if cleaned == prefix || strings.HasPrefix(cleaned, prefix+"/") {
			return "", fmt.Errorf("bind volumeSource %q targets a protected system directory", cleaned)
		}
	}
	return cleaned, nil
}

// Overridable helper hooks for unit testing without requiring a live Docker daemon.
var (
	volumeArchiveRunner = runDockerVolumeArchive
	volumeExtractRunner = runDockerVolumeExtract
	localAgentDataDir   = "/data"
)

func resolveLocalVolumeBackupDir(explicitDir string) string {
	if dir := strings.TrimSpace(explicitDir); dir != "" {
		return dir
	}
	if envDir := strings.TrimSpace(os.Getenv("TAKO_VOLUME_BACKUP_DIR")); envDir != "" {
		return envDir
	}
	if info, err := os.Stat(localAgentDataDir); err == nil && info.IsDir() {
		return filepath.Join(localAgentDataDir, "volume-backups")
	}
	return defaultLocalVolumeBackupDir
}

// ExecuteVolumeBackup creates a compressed tar.gz archive of a Docker volume or bind mount
// using an ephemeral Alpine helper container, computes its SHA-256 checksum, and uploads
// it via presigned HTTP PUT (or persists it locally when no presigned URL is provided).
func ExecuteVolumeBackup(ctx context.Context, dockerCli *Client, payload VolumeBackupPayload) (VolumeBackupResult, error) {
	cleanSource, err := ValidateVolumeBackupSource(payload.VolumeType, payload.VolumeSource)
	if err != nil {
		return VolumeBackupResult{}, err
	}
	vType := strings.ToLower(strings.TrimSpace(payload.VolumeType))
	if vType == "" {
		vType = "volume"
	}

	filename := strings.TrimSpace(payload.Filename)
	if !safeBackupFilenameRe.MatchString(filename) {
		return VolumeBackupResult{}, fmt.Errorf("invalid backup filename %q", payload.Filename)
	}

	useS3 := strings.TrimSpace(payload.PresignedPutURL) != ""
	var archiveDir string
	if useS3 {
		tmpDir, mkErr := os.MkdirTemp("", "tako-vol-backup-*")
		if mkErr != nil {
			return VolumeBackupResult{}, fmt.Errorf("create temp backup dir: %w", mkErr)
		}
		defer os.RemoveAll(tmpDir)
		archiveDir = tmpDir
	} else {
		archiveDir = resolveLocalVolumeBackupDir(payload.LocalDir)
		if err := os.MkdirAll(archiveDir, 0o700); err != nil {
			return VolumeBackupResult{}, fmt.Errorf("create local backup dir: %w", err)
		}
	}

	archivePath := filepath.Join(archiveDir, filename)
	if err := volumeArchiveRunner(ctx, dockerCli, vType, cleanSource, archivePath); err != nil {
		return VolumeBackupResult{}, fmt.Errorf("archive volume failed: %w", err)
	}

	sizeBytes, checksum, err := hashFileSHA256(archivePath)
	if err != nil {
		return VolumeBackupResult{}, fmt.Errorf("checksum archive failed: %w", err)
	}

	if useS3 {
		if err := uploadFileToPresignedURL(ctx, payload.PresignedPutURL, archivePath, sizeBytes); err != nil {
			return VolumeBackupResult{}, fmt.Errorf("upload backup to S3 failed: %w", err)
		}
		return VolumeBackupResult{
			SizeBytes:     sizeBytes,
			Checksum:      checksum,
			StorageSource: "s3",
		}, nil
	}

	return VolumeBackupResult{
		SizeBytes:     sizeBytes,
		Checksum:      checksum,
		StorageSource: "local",
		LocalPath:     archivePath,
	}, nil
}

// DeleteVolumeBackup deletes a backup that is stored on this node. One that is already gone is no error.
func DeleteVolumeBackup(payload VolumeBackupDeletePayload) error {
	if !takoBackupFilenameRe.MatchString(payload.Filename) {
		return fmt.Errorf("invalid backup filename %q", payload.Filename)
	}
	err := os.Remove(filepath.Join(resolveLocalVolumeBackupDir(payload.LocalDir), payload.Filename))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete the backup: %w", err)
	}
	return nil
}

// ExecuteVolumeRestore downloads a backup archive (or reads it locally), verifies its SHA-256
// checksum when expectedChecksum is set, and extracts it into the target Docker volume or bind mount.
func ExecuteVolumeRestore(ctx context.Context, dockerCli *Client, payload VolumeRestorePayload) error {
	cleanSource, err := ValidateVolumeBackupSource(payload.VolumeType, payload.VolumeSource)
	if err != nil {
		return err
	}
	vType := strings.ToLower(strings.TrimSpace(payload.VolumeType))
	if vType == "" {
		vType = "volume"
	}

	var archivePath string
	if strings.TrimSpace(payload.PresignedGetURL) != "" {
		tmpDir, mkErr := os.MkdirTemp("", "tako-vol-restore-*")
		if mkErr != nil {
			return fmt.Errorf("create temp restore dir: %w", mkErr)
		}
		defer os.RemoveAll(tmpDir)

		filename := strings.TrimSpace(payload.Filename)
		if !safeBackupFilenameRe.MatchString(filename) {
			filename = "restore.tar.gz"
		}
		archivePath = filepath.Join(tmpDir, filename)
		if err := downloadFileFromPresignedURL(ctx, payload.PresignedGetURL, archivePath); err != nil {
			return fmt.Errorf("download backup archive failed: %w", err)
		}
	} else {
		localPath := strings.TrimSpace(payload.LocalPath)
		if localPath != "" {
			if strings.Contains(localPath, "..") || !strings.HasPrefix(localPath, "/") {
				return fmt.Errorf("invalid local backup archive path")
			}
			archivePath = filepath.Clean(localPath)
		} else {
			filename := strings.TrimSpace(payload.Filename)
			if !safeBackupFilenameRe.MatchString(filename) {
				return fmt.Errorf("invalid local backup archive path")
			}
			archivePath = filepath.Join(resolveLocalVolumeBackupDir(""), filename)
		}
	}

	if expected := strings.TrimSpace(payload.ExpectedChecksum); expected != "" {
		_, actual, err := hashFileSHA256(archivePath)
		if err != nil {
			return fmt.Errorf("verify backup checksum failed: %w", err)
		}
		if !strings.EqualFold(actual, expected) {
			return fmt.Errorf("backup checksum mismatch: expected %s, got %s", expected, actual)
		}
	}

	if err := volumeExtractRunner(ctx, dockerCli, vType, cleanSource, archivePath); err != nil {
		return fmt.Errorf("extract volume backup failed: %w", err)
	}
	return nil
}

func hashFileSHA256(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

func uploadFileToPresignedURL(ctx context.Context, putURL, filePath string, sizeBytes int64) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, putURL, f)
	if err != nil {
		return err
	}
	req.ContentLength = sizeBytes
	req.Header.Set("Content-Type", "application/gzip")

	client := &http.Client{Timeout: transferTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// transferTimeout matches how long the master waits for a volume backup or restore.
const transferTimeout = 6 * time.Hour

func downloadFileFromPresignedURL(ctx context.Context, getURL, destPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, getURL, nil)
	if err != nil {
		return err
	}

	client := &http.Client{Timeout: transferTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func ensureHelperImage(ctx context.Context, c *Client, img string) error {
	if _, _, err := c.cli.ImageInspectWithRaw(ctx, img); err == nil {
		return nil
	}
	rc, err := c.cli.ImagePull(ctx, img, image.PullOptions{})
	if err != nil {
		return fmt.Errorf("pull helper image %s: %w", img, err)
	}
	defer rc.Close()
	_, _ = io.Copy(io.Discard, rc)
	return nil
}

func runDockerVolumeArchive(ctx context.Context, c *Client, _ string, source, archivePath string) error {
	if c == nil || c.cli == nil {
		return fmt.Errorf("docker client not available")
	}
	if err := ensureHelperImage(ctx, c, AlpineImage); err != nil {
		return err
	}

	helperName := fmt.Sprintf("tako-vol-backup-%d", time.Now().UnixNano())

	resp, err := c.cli.ContainerCreate(
		ctx,
		&container.Config{
			Image:        AlpineImage,
			Cmd:          []string{"tar", "-czf", "-", "-C", "/source", "."},
			AttachStdout: true,
			AttachStderr: true,
			Tty:          false,
		},
		&container.HostConfig{
			Binds: []string{
				source + ":/source:ro",
			},
		},
		nil,
		nil,
		helperName,
	)
	if err != nil {
		return fmt.Errorf("create backup helper container: %w", err)
	}
	defer func() {
		rmCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.cli.ContainerRemove(rmCtx, resp.ID, container.RemoveOptions{Force: true})
	}()

	attachResp, err := c.cli.ContainerAttach(ctx, resp.ID, container.AttachOptions{
		Stream: true,
		Stdout: true,
		Stderr: true,
	})
	if err != nil {
		return fmt.Errorf("attach backup helper container: %w", err)
	}
	defer attachResp.Close()

	outFile, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create local archive file: %w", err)
	}
	success := false
	defer func() {
		if !success {
			_ = os.Remove(archivePath)
		}
	}()

	if err := c.cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		_ = outFile.Close()
		return fmt.Errorf("start backup helper container: %w", err)
	}

	var errBuf bytes.Buffer
	copyErrCh := make(chan error, 1)
	go func() {
		_, copyErr := stdcopy.StdCopy(outFile, &errBuf, attachResp.Reader)
		copyErrCh <- copyErr
	}()

	var copyErr error
	select {
	case copyErr = <-copyErrCh:
	case <-ctx.Done():
		attachResp.Close()
		<-copyErrCh
		_ = outFile.Close()
		return ctx.Err()
	}

	closeErr := outFile.Close()
	attachResp.Close()

	statusCh, errCh := c.cli.ContainerWait(ctx, resp.ID, container.WaitConditionNotRunning)
	select {
	case waitErr := <-errCh:
		if waitErr != nil {
			return fmt.Errorf("wait backup helper container: %w", waitErr)
		}
	case st := <-statusCh:
		if st.StatusCode != 0 {
			if msg := strings.TrimSpace(errBuf.String()); msg != "" {
				return fmt.Errorf("backup helper container exited with status %d: %s", st.StatusCode, msg)
			}
			return fmt.Errorf("backup helper container exited with status %d", st.StatusCode)
		}
	case <-ctx.Done():
		return ctx.Err()
	}

	if copyErr != nil {
		if msg := strings.TrimSpace(errBuf.String()); msg != "" {
			return fmt.Errorf("stream backup archive failed: %w (%s)", copyErr, msg)
		}
		return fmt.Errorf("stream backup archive failed: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close local archive file: %w", closeErr)
	}

	success = true
	return nil
}

func runDockerVolumeExtract(ctx context.Context, c *Client, _ string, source, archivePath string) error {
	if c == nil || c.cli == nil {
		return fmt.Errorf("docker client not available")
	}
	inFile, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open backup archive: %w", err)
	}
	defer inFile.Close()

	if err := ensureHelperImage(ctx, c, AlpineImage); err != nil {
		return err
	}

	helperName := fmt.Sprintf("tako-vol-restore-%d", time.Now().UnixNano())

	resp, err := c.cli.ContainerCreate(
		ctx,
		&container.Config{
			Image:        AlpineImage,
			Cmd:          []string{"sh", "-c", "find /target -mindepth 1 -maxdepth 1 -exec rm -rf {} + && tar -xzf - -C /target"},
			OpenStdin:    true,
			StdinOnce:    true,
			AttachStdin:  true,
			AttachStdout: true,
			AttachStderr: true,
			Tty:          false,
		},
		&container.HostConfig{
			Binds: []string{
				source + ":/target",
			},
		},
		nil,
		nil,
		helperName,
	)
	if err != nil {
		return fmt.Errorf("create restore helper container: %w", err)
	}
	defer func() {
		rmCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.cli.ContainerRemove(rmCtx, resp.ID, container.RemoveOptions{Force: true})
	}()

	attachResp, err := c.cli.ContainerAttach(ctx, resp.ID, container.AttachOptions{
		Stream: true,
		Stdin:  true,
		Stdout: true,
		Stderr: true,
	})
	if err != nil {
		return fmt.Errorf("attach restore helper container: %w", err)
	}
	defer attachResp.Close()

	if err := c.cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		return fmt.Errorf("start restore helper container: %w", err)
	}

	var errBuf bytes.Buffer
	readErrCh := make(chan error, 1)
	go func() {
		_, readErr := stdcopy.StdCopy(io.Discard, &errBuf, attachResp.Reader)
		readErrCh <- readErr
	}()

	writeErrCh := make(chan error, 1)
	go func() {
		_, writeErr := io.Copy(attachResp.Conn, inFile)
		_ = attachResp.CloseWrite()
		writeErrCh <- writeErr
	}()

	var writeErr, readErr error
	var writeDone, readDone bool
	for !writeDone || !readDone {
		select {
		case writeErr = <-writeErrCh:
			writeDone = true
			writeErrCh = nil
		case readErr = <-readErrCh:
			readDone = true
			readErrCh = nil
		case <-ctx.Done():
			attachResp.Close()
			if !writeDone {
				<-writeErrCh
			}
			if !readDone {
				<-readErrCh
			}
			return ctx.Err()
		}
	}
	attachResp.Close()

	statusCh, errCh := c.cli.ContainerWait(ctx, resp.ID, container.WaitConditionNotRunning)
	select {
	case waitErr := <-errCh:
		if waitErr != nil {
			return fmt.Errorf("wait restore helper container: %w", waitErr)
		}
	case st := <-statusCh:
		if st.StatusCode != 0 {
			if msg := strings.TrimSpace(errBuf.String()); msg != "" {
				return fmt.Errorf("restore helper container exited with status %d: %s", st.StatusCode, msg)
			}
			return fmt.Errorf("restore helper container exited with status %d", st.StatusCode)
		}
	case <-ctx.Done():
		return ctx.Err()
	}

	if writeErr != nil {
		if msg := strings.TrimSpace(errBuf.String()); msg != "" {
			return fmt.Errorf("stream restore archive failed: %w (%s)", writeErr, msg)
		}
		return fmt.Errorf("stream restore archive failed: %w", writeErr)
	}
	if readErr != nil {
		return fmt.Errorf("read restore helper output failed: %w", readErr)
	}
	return nil
}
