package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"filippo.io/age"
	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
)

// ClusterBackupSnapshot represents a point-in-time database and service configuration backup snapshot.
type ClusterBackupSnapshot struct {
	ID        string  `json:"id"`
	Filename  string  `json:"filename"`
	SizeBytes int64   `json:"sizeBytes"`
	SizeMb    float64 `json:"sizeMb"`
	Checksum  string  `json:"checksum"`
	Status    string  `json:"status"`
	Source    string  `json:"source,omitempty"`
	Label     string  `json:"label,omitempty"` // why it was taken, for example the channel and build it was taken on
	CreatedAt string  `json:"createdAt"`
	// Origin is what took it: manual, scheduled or pre_update. Empty when that was not recorded.
	Origin string `json:"origin,omitempty"`
	Pinned bool   `json:"pinned,omitempty"`
	// S3BucketID is the configured bucket the copy was uploaded to, and S3Error why there is none.
	S3BucketID string `json:"s3BucketId,omitempty"`
	S3Error    string `json:"s3Error,omitempty"`
	// Locations is where a copy exists now: local, s3 or both. Worked out when listing.
	Locations []string `json:"locations,omitempty"`
	// Locked says why the snapshot cannot be deleted. Worked out when listing.
	Locked    string `json:"locked,omitempty"`
	Encrypted bool   `json:"encrypted,omitempty"`
}

// S3BucketConfig contains connection credentials for S3/MinIO compatible object storage.
type S3BucketConfig struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
	IsDefault       bool   `json:"isDefault"`
	// ForcePathStyle is nil for buckets stored without the choice; they use path-style addresses.
	ForcePathStyle *bool `json:"forcePathStyle,omitempty"`
}

// objectURL returns the address of an object, or of the bucket itself when key is empty.
func (b *S3BucketConfig) objectURL(key string) string {
	endpoint := strings.TrimRight(strings.TrimSpace(b.Endpoint), "/")
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	address := endpoint + "/" + url.PathEscape(b.Bucket)
	if u, err := url.Parse(endpoint); err == nil && b.ForcePathStyle != nil && !*b.ForcePathStyle && canUseBucketHost(u, b.Bucket) {
		address = fmt.Sprintf("%s://%s.%s%s", u.Scheme, b.Bucket, u.Host, u.EscapedPath())
	}
	if key == "" {
		return address
	}
	return address + "/" + escapeS3ObjectKey(key)
}

// canUseBucketHost reports whether bucket.host can resolve and match a certificate.
func canUseBucketHost(endpoint *url.URL, bucket string) bool {
	host := endpoint.Hostname()
	return strings.Contains(host, ".") && net.ParseIP(host) == nil && !strings.Contains(bucket, ".") &&
		!strings.HasSuffix(host, ".r2.cloudflarestorage.com")
}

// getBackupDir resolves and creates the directory where local cluster backup files are kept.
func getBackupDir() string {
	backupDir := os.Getenv("TAKO_BACKUP_DIR")
	if backupDir == "" {
		backupDir = "/data/backups"
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		backupDir = filepath.Join(os.TempDir(), "tako-backups")
		_ = os.MkdirAll(backupDir, 0o755)
	}
	return backupDir
}

func registerBackupRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/backups", func(r chi.Router) {
		r.Get("/status", handleBackupStatus(orch))

		// GET /api/v1/backups/snapshots
		r.Get("/snapshots", func(w http.ResponseWriter, r *http.Request) {
			snapshots, listErr := listAllSnapshots(r.Context(), orch)
			if listErr != nil {
				w.Header().Set(warningHeader, unreadableBucket(listErr))
			}
			lockSnapshots(snapshots)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(snapshots)
		})

		// POST /api/v1/backups/snapshot - Execute live SQLite VACUUM snapshot and optional S3 sync
		r.With(RequireAdmin).Post("/snapshot", func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			snap, err := ExecuteSnapshot(r.Context(), orch)
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err.Error()), http.StatusInternalServerError)
				return
			}

			durationMs := time.Since(start).Milliseconds()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":             true,
				"snapshotSizeMb": snap.SizeMb,
				"durationMs":     durationMs,
				"snapshot":       snap,
			})
		})

		r.With(RequireAdmin).Patch("/snapshots/{id}", handlePinSnapshot(orch))
		r.With(RequireAdmin).Delete("/snapshots/{id}", handleDeleteSnapshot(orch))
		r.With(RequireAdmin).Get("/snapshots/{id}/download", handleDownloadSnapshot(orch))
		r.With(RequireAdmin).Get("/snapshot-encryption", handleSnapshotEncryption(orch))
		r.With(RequireAdmin).Put("/snapshot-encryption", handleSetSnapshotEncryption(orch))
		r.With(RequireAdmin).Post("/snapshot-encryption/key", handleGenerateSnapshotKey)

		// POST /api/v1/backups/restore
		r.With(RequireAdmin).Post("/restore", func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				SnapshotID string `json:"snapshotId"`
				Identity   string `json:"identity,omitempty"`
			}
			if err := DecodeJSON(r, &req); err != nil || req.SnapshotID == "" {
				http.Error(w, `{"error":"invalid request body: snapshotId required"}`, http.StatusBadRequest)
				return
			}

			target, err := executeRestore(r.Context(), orch, req.SnapshotID, req.Identity)
			if err != nil {
				if errors.Is(err, errSnapshotKey) {
					RespondError(w, http.StatusBadRequest, err.Error())
					return
				}
				RespondError(w, http.StatusInternalServerError, "restore failed: "+err.Error())
				return
			}

			message := "Checksum verified. Restored from " + target.Filename
			if !target.hasDatabaseChecksum() {
				message = "Restored from " + target.Filename + ". Its checksum was not verified, because this server has no record of it."
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"message": message,
			})
		})
	})
}

// ExecuteSnapshot performs an online SQLite snapshot via VACUUM INTO, archives it to .tar.gz,
// optionally syncs with default S3 destination, and updates cluster_settings.
func ExecuteSnapshot(ctx context.Context, orch *orchestrator.Orchestrator) (*ClusterBackupSnapshot, error) {
	return takeSnapshot(ctx, orch, snapshotManual, "")
}

// ExecuteLabeledSnapshot takes the snapshot that precedes an update. The label is kept in the
// snapshot list and the audit log, so it says what it was taken before.
func ExecuteLabeledSnapshot(ctx context.Context, orch *orchestrator.Orchestrator, label string) (*ClusterBackupSnapshot, error) {
	return takeSnapshot(ctx, orch, snapshotPreUpdate, label)
}

var snapshotArchiveMu sync.Mutex

// createSnapshotArchive writes a scrubbed copy of the database into a new archive. It returns the
// time the archive is named after, which moves on while that second already has one.
func createSnapshotArchive(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) (time.Time, string, string, error) {
	snapshotArchiveMu.Lock()
	defer snapshotArchiveMu.Unlock()

	backupDir := getBackupDir()
	recipient, err := snapshotRecipient(ctx, orch)
	if err != nil {
		return now, "", "", err
	}
	suffix := ".tar.gz"
	if recipient != nil {
		suffix = encryptedSnapshotSuffix
	}
	var archivePath string
	for ; ; now = now.Add(time.Second) {
		stem := filepath.Join(backupDir, snapshotFilePrefix+now.Format("2006-01-02-150405"))
		_, plainErr := os.Stat(stem + ".tar.gz")
		_, encryptedErr := os.Stat(stem + encryptedSnapshotSuffix)
		if os.IsNotExist(plainErr) && os.IsNotExist(encryptedErr) {
			archivePath = stem + suffix
			break
		}
		for _, err := range []error{plainErr, encryptedErr} {
			if err != nil && !os.IsNotExist(err) {
				return now, "", "", fmt.Errorf("failed to create archive: %w", err)
			}
		}
	}

	tempDir, err := os.MkdirTemp(backupDir, ".snapshot-")
	if err != nil {
		return now, "", "", fmt.Errorf("failed to create snapshot scratch directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	tempDBPath := filepath.Join(tempDir, "tako.db")
	if _, err := orch.DB().ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", tempDBPath)); err != nil {
		return now, "", "", fmt.Errorf("sqlite vacuum failed: %w", err)
	}
	if err := scrubSnapshotDB(ctx, tempDBPath); err != nil {
		return now, "", "", fmt.Errorf("failed to scrub credentials from snapshot db: %w", err)
	}

	src, err := os.Open(tempDBPath)
	if err != nil {
		return now, "", "", fmt.Errorf("failed to open snapshot db: %w", err)
	}
	defer src.Close()
	fi, err := src.Stat()
	if err != nil {
		return now, "", "", fmt.Errorf("failed to read snapshot db: %w", err)
	}
	hasher := sha256.New()
	if err := writeSnapshotTarGz(archivePath, now, recipient, archiveEntry{"tako.db", fi.Size(), io.TeeReader(src, hasher)}); err != nil {
		return now, "", "", fmt.Errorf("failed to write archive: %w", err)
	}
	return now, archivePath, databaseChecksumPrefix + hex.EncodeToString(hasher.Sum(nil)), nil
}

type archiveEntry struct {
	name string
	size int64
	data io.Reader
}

// writeTarGz creates path in one step: it appears only once everything is written and on disk.
func writeTarGz(path string, modTime time.Time, entries ...archiveEntry) error {
	return writeSnapshotTarGz(path, modTime, nil, entries...)
}

func writeSnapshotTarGz(path string, modTime time.Time, recipient *age.X25519Recipient, entries ...archiveEntry) (err error) {
	tmp := path + ".partial"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	var out io.Writer = f
	var encrypted io.WriteCloser
	if recipient != nil {
		encrypted, err = age.Encrypt(f, recipient)
		if err != nil {
			return err
		}
		out = encrypted
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: e.size, ModTime: modTime}); err != nil {
			return err
		}
		if _, err := io.Copy(tw, e.data); err != nil {
			return err
		}
	}
	err = errors.Join(tw.Close(), gz.Close())
	if encrypted != nil {
		err = errors.Join(err, encrypted.Close())
	}
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// backupScheduleMu guards the read-change-write of the backup_schedule setting.
var backupScheduleMu sync.Mutex

// recordScheduledBackup notes a finished snapshot in the schedule as it is now.
func recordScheduledBackup(ctx context.Context, orch *orchestrator.Orchestrator, at string) {
	backupScheduleMu.Lock()
	defer backupScheduleMu.Unlock()
	var sched map[string]any
	if row, err := orch.Queries().GetSetting(ctx, "backup_schedule"); err == nil {
		_ = json.Unmarshal([]byte(row.Value), &sched)
	}
	if sched == nil {
		sched = map[string]any{}
	}
	sched["lastBackupAt"], sched["lastBackupStatus"] = at, "success"
	data, err := json.Marshal(sched)
	if err == nil {
		_, err = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "backup_schedule", Value: string(data)})
	}
	if err != nil {
		log.Printf("[tako-backups] failed to record the snapshot in the schedule: %v", err)
	}
}

func takeSnapshot(ctx context.Context, orch *orchestrator.Orchestrator, origin, label string) (*ClusterBackupSnapshot, error) {
	start := time.Now()
	now, archivePath, checksum, err := createSnapshotArchive(ctx, orch, start.UTC())
	if err != nil {
		return nil, err
	}
	snapshotID := fmt.Sprintf("snap-%d", now.UnixMilli())
	filename := filepath.Base(archivePath)

	finalFi, _ := os.Stat(archivePath)
	var sizeBytes int64
	if finalFi != nil {
		sizeBytes = finalFi.Size()
	}
	sizeMb := float64(sizeBytes) / (1024.0 * 1024.0)

	snapshot := ClusterBackupSnapshot{
		ID:        snapshotID,
		Filename:  filename,
		Encrypted: encryptedSnapshot(filename),
		SizeBytes: sizeBytes,
		SizeMb:    float64(int(sizeMb*100)) / 100,
		Checksum:  checksum,
		Status:    "completed",
		Label:     label,
		Origin:    origin,
		CreatedAt: now.Format(time.RFC3339),
	}

	// Optional S3 destination upload
	if bucket := selectTargetS3Bucket(ctx, orch); bucket != nil {
		if err := uploadSnapshotToS3(ctx, orch, archivePath, filename, bucket.ID); err != nil {
			log.Printf("[tako-backups] warning: s3 sync failed: %v", err)
			snapshot.S3Error = err.Error()
		} else {
			snapshot.S3BucketID = bucket.ID
		}
	}

	updateSnapshotCatalog(ctx, orch, func(list []ClusterBackupSnapshot) []ClusterBackupSnapshot {
		return append([]ClusterBackupSnapshot{snapshot}, list...)
	})

	recordScheduledBackup(ctx, orch, snapshot.CreatedAt)

	durationMs := time.Since(start).Milliseconds()
	_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
		Action:     "create_backup_snapshot",
		TargetType: "cluster",
		TargetID:   snapshotID,
		TargetName: filename,
		Metadata: map[string]any{
			"filename":   filename,
			"sizeMb":     snapshot.SizeMb,
			"checksum":   checksum,
			"durationMs": durationMs,
			"label":      label,
			"origin":     origin,
		},
	})

	return &snapshot, nil
}

// isSafeSnapshotFilename rejects path traversal attempts and ensures a plain .tar.gz archive basename.
func isSafeSnapshotFilename(name string) bool {
	if name == "" || strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, `\`) {
		return false
	}
	if filepath.Base(name) != name {
		return false
	}
	return strings.HasSuffix(name, ".tar.gz")
}

// maxSnapshotBytes bounds an archive that is downloaded and the database inside one, so that a
// crafted snapshot cannot fill the disk of the master.
var maxSnapshotBytes int64 = 8 << 30

const databaseChecksumPrefix = "sha256:"

// hasDatabaseChecksum reports whether the hash of the database was recorded when the snapshot was
// taken. An archive that was only found in the bucket has the ETag of S3 there, or nothing.
func (s ClusterBackupSnapshot) hasDatabaseChecksum() bool {
	return strings.HasPrefix(s.Checksum, databaseChecksumPrefix)
}

// extractSnapshotDB writes the database of an archive to dest and returns its checksum.
func extractSnapshotDB(archivePath, dest string) (string, error) {
	return extractSnapshotDBWithIdentity(archivePath, dest, nil)
}

func extractSnapshotDBWithIdentity(archivePath, dest string, identity *age.X25519Identity) (string, error) {
	archiveFile, err := os.Open(archivePath)
	if err != nil {
		return "", fmt.Errorf("snapshot archive not found on disk: %w", err)
	}
	defer archiveFile.Close()

	var source io.Reader = archiveFile
	if encryptedSnapshot(archivePath) {
		source, err = decryptSnapshot(source, identity)
		if err != nil {
			return "", err
		}
	}
	gzReader, err := gzip.NewReader(source)
	if err != nil {
		return "", fmt.Errorf("failed to decompress gzip archive: %w", err)
	}
	defer gzReader.Close()

	var input io.Reader = gzReader
	var bounded *io.LimitedReader
	if encryptedSnapshot(archivePath) {
		bounded = &io.LimitedReader{R: gzReader, N: maxSnapshotBytes + (1 << 20)}
		input = bounded
	}
	tarReader := tar.NewReader(input)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			return "", errors.New("invalid archive: tako.db missing from snapshot")
		}
		if err != nil {
			return "", fmt.Errorf("tar reading error: %w", err)
		}
		if !strings.HasSuffix(header.Name, ".db") {
			continue
		}
		if header.Size > maxSnapshotBytes {
			return "", fmt.Errorf("the database in the archive has %d bytes, more than the limit of %d", header.Size, maxSnapshotBytes)
		}
		outFile, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return "", fmt.Errorf("failed to create temp restore db: %w", err)
		}
		hasher := sha256.New()
		_, err = io.Copy(io.MultiWriter(outFile, hasher), tarReader)
		if err := errors.Join(err, outFile.Close()); err != nil {
			return "", fmt.Errorf("failed to extract db from archive: %w", err)
		}
		if bounded != nil {
			// Read through the encrypted end of the stream before the caller trusts the database.
			if _, err := io.Copy(io.Discard, bounded); err != nil || bounded.N == 0 {
				return "", errors.New("the encrypted snapshot is damaged or larger than the restore limit")
			}
		}
		return databaseChecksumPrefix + hex.EncodeToString(hasher.Sum(nil)), nil
	}
}

// restoredTables come back from a snapshot, parents before their children.
var restoredTables = []string{
	"users",
	"user_avatars",
	"projects",
	"nodes",
	"pki_rotation_nodes",
	"registries",
	"cluster_settings",
	"pki_authority",
	"node_retention_policies",
	"project_env_vars",
	"services",
	"node_fugu",
	"service_fugu",
	"fugu_bans",
	"fugu_rules",
	"fugu_rule_matches",
	"service_upstreams",
	"service_deploy_keys",
	"service_rate_limits",
	"service_domains",
	"domain_certificates",
	"domain_dns",
	"service_env_vars",
	"service_ops",
	"service_icons",
	"service_image_checks",
	"service_health",
	"service_health_clock",
	"service_oom_events",
	"service_volume_backup_configs",
	"service_volume_backups",
	"service_backups",
	"service_restores",
	"cron_jobs",
	"cron_job_runs",
	"deployments",
	"node_metrics",
	"audit_logs",
}

// ExecuteRestore extracts the snapshot archive and applies its state to the control plane. A
// database that differs from the recorded checksum is refused before anything changes.
// When the archive is missing locally and an S3/R2 bucket is configured, it downloads it from S3 first.
func ExecuteRestore(ctx context.Context, orch *orchestrator.Orchestrator, snapshotID string) (*ClusterBackupSnapshot, error) {
	return executeRestore(ctx, orch, snapshotID, "")
}

func executeRestore(ctx context.Context, orch *orchestrator.Orchestrator, snapshotID, key string) (*ClusterBackupSnapshot, error) {
	if strings.Contains(snapshotID, "..") || strings.Contains(snapshotID, "/") || strings.Contains(snapshotID, `\`) {
		return nil, fmt.Errorf("invalid snapshot identifier")
	}

	snapshots, listErr := listAllSnapshots(ctx, orch)
	var target *ClusterBackupSnapshot
	for _, s := range snapshots {
		if s.ID == snapshotID || s.Filename == snapshotID {
			sCopy := s
			target = &sCopy
			break
		}
	}

	if target == nil && listErr != nil {
		return nil, errors.New(unreadableBucket(listErr))
	}
	if target == nil {
		return nil, fmt.Errorf("snapshot %s not found in control plane catalog", snapshotID)
	}

	if !isSafeClusterSnapshotFilename(target.Filename) {
		return nil, fmt.Errorf("invalid snapshot filename: %s", target.Filename)
	}
	identity, err := snapshotIdentity(target.Filename, key)
	if err != nil {
		return nil, err
	}

	backupDir := getBackupDir()
	archivePath := filepath.Join(backupDir, target.Filename)

	downloaded := false
	if _, err := os.Stat(archivePath); os.IsNotExist(err) {
		if dlErr := downloadSnapshotFromS3(ctx, snapshotBucket(ctx, orch, *target), target.Filename, archivePath); dlErr != nil {
			return nil, fmt.Errorf("snapshot archive not found locally and S3 download failed: %w", dlErr)
		}
		downloaded = true
	}

	tempDir, err := os.MkdirTemp(backupDir, ".restore-")
	if err != nil {
		return nil, fmt.Errorf("failed to create restore scratch directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	tempRestoreDBPath := filepath.Join(tempDir, "tako.db")
	checksum, err := extractSnapshotDBWithIdentity(archivePath, tempRestoreDBPath, identity)
	if err == nil && target.hasDatabaseChecksum() && checksum != target.Checksum {
		err = errors.New("the checksum of the database in the archive is not the recorded one, so the archive was changed or is damaged; nothing was restored")
	}
	if err != nil {
		if downloaded {
			_ = os.Remove(archivePath)
		}
		return nil, err
	}

	catalog := listStoredSnapshots(ctx, orch)
	snapshotArchiveMu.Lock()
	defer snapshotArchiveMu.Unlock()
	kept, err := currentCredentials(ctx, orch)
	if err != nil {
		return nil, err
	}
	conn, err := orch.DB().Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to obtain database connection: %w", err)
	}
	defer conn.Close()

	// Attach backup database outside transaction on this dedicated connection
	attachQuery := fmt.Sprintf("ATTACH DATABASE '%s' AS backup_db", tempRestoreDBPath)
	if _, err := conn.ExecContext(ctx, attachQuery); err != nil {
		return nil, fmt.Errorf("failed to attach restore db: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "DETACH DATABASE backup_db")
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback()

	// Clearing the users takes their passkeys along. Those are not in the way of a snapshot, so they stay.
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE kept_passkeys AS SELECT * FROM main.user_passkeys"); err != nil {
		return nil, fmt.Errorf("failed to keep the passkeys: %w", err)
	}
	restoreNodes, err := keepNodes(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to keep the nodes: %w", err)
	}

	// Children before parents. A snapshot must not bring back spent or revoked access.
	cleared := append(slices.Clone(restoredTables), "enrollment_tokens", "maintenance_bypass_links")
	slices.Reverse(cleared)
	for _, table := range cleared {
		if !sqliteTableExists(ctx, tx, "main", table) {
			continue
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM main.%s", quoteSQLiteIdent(table))); err != nil {
			return nil, fmt.Errorf("failed to clear table %s: %w", table, err)
		}
	}

	// The columns that both have, so snapshots of older and newer versions restore with the defaults of
	// this one.
	for _, table := range restoredTables {
		if !sqliteTableExists(ctx, tx, "main", table) || !sqliteTableExists(ctx, tx, "backup_db", table) {
			continue
		}
		mainCols, err := sqliteTableColumns(ctx, tx, "main", table)
		if err != nil {
			return nil, fmt.Errorf("failed to inspect main.%s columns: %w", table, err)
		}
		backupCols, err := sqliteTableColumns(ctx, tx, "backup_db", table)
		if err != nil {
			return nil, fmt.Errorf("failed to inspect backup_db.%s columns: %w", table, err)
		}
		commonCols := intersectTableColumns(mainCols, backupCols)
		if len(commonCols) == 0 {
			continue
		}

		quotedCols := make([]string, len(commonCols))
		for i, col := range commonCols {
			quotedCols[i] = quoteSQLiteIdent(col)
		}
		colList := strings.Join(quotedCols, ", ")
		qTable := quoteSQLiteIdent(table)
		insertSQL := fmt.Sprintf("INSERT INTO main.%s (%s) SELECT %s FROM backup_db.%s", qTable, colList, colList, qTable)
		if _, err := tx.ExecContext(ctx, insertSQL); err != nil {
			return nil, fmt.Errorf("failed to populate table %s: %w", table, err)
		}
	}

	if err := restoreNodes(); err != nil {
		return nil, fmt.Errorf("failed to keep the nodes: %w", err)
	}
	if err := kept.putBack(ctx, tx); err != nil {
		return nil, fmt.Errorf("failed to keep the current credentials: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO main.user_passkeys SELECT * FROM kept_passkeys WHERE user_id IN (SELECT id FROM main.users);
		DROP TABLE kept_passkeys`); err != nil {
		return nil, fmt.Errorf("failed to keep the passkeys: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit restore transaction: %w", err)
	}

	failInterruptedVolumeBackups(ctx, orch)
	failInterruptedServiceBackups(ctx, orch)
	failInterruptedServiceRestores(ctx, orch)

	// The restored catalog is as old as the snapshot, so the current one stays. The restored one
	// only adds what it knows about archives this server found in the bucket.
	updateSnapshotCatalog(ctx, orch, func(restored []ClusterBackupSnapshot) []ClusterBackupSnapshot {
		has := func(list []ClusterBackupSnapshot, name string) bool {
			return slices.ContainsFunc(list, func(s ClusterBackupSnapshot) bool { return s.Filename == name })
		}
		for _, s := range restored {
			if has(snapshots, s.Filename) && !has(catalog, s.Filename) {
				catalog = append(catalog, s)
			}
		}
		return catalog
	})

	_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
		Action:     "restore_backup_snapshot",
		TargetType: "cluster",
		TargetID:   target.ID,
		TargetName: target.Filename,
		Metadata: map[string]any{
			"checksum": target.Checksum,
			"verified": target.hasDatabaseChecksum(),
		},
	})

	return target, nil
}

func quoteSQLiteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func sqliteTableExists(ctx context.Context, tx *sql.Tx, schema, table string) bool {
	var count int
	query := fmt.Sprintf("SELECT count(*) FROM %s.sqlite_master WHERE type='table' AND name=?", schema)
	if err := tx.QueryRowContext(ctx, query, table).Scan(&count); err != nil {
		return false
	}
	return count > 0
}

func sqliteTableColumns(ctx context.Context, tx *sql.Tx, schema, table string) ([]string, error) {
	query := fmt.Sprintf("PRAGMA %s.table_info(%s)", schema, quoteSQLiteIdent(table))
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cols []string
	for rows.Next() {
		var (
			cid     int
			name    string
			colType string
			notNull int
			dfltVal sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltVal, &pk); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cols, nil
}

func intersectTableColumns(mainCols, backupCols []string) []string {
	backupSet := make(map[string]bool, len(backupCols))
	for _, c := range backupCols {
		backupSet[c] = true
	}
	common := make([]string, 0, len(mainCols))
	for _, c := range mainCols {
		if backupSet[c] {
			common = append(common, c)
		}
	}
	return common
}

// StartBackupScheduler initializes background checking for automated cluster backup snapshots.
func StartBackupScheduler(ctx context.Context, orch *orchestrator.Orchestrator, checkInterval time.Duration) {
	go func() {
		ticker := time.NewTicker(checkInterval)
		defer ticker.Stop()

		var lastPrune, lastFailure time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// Kept in memory: with a full disk the failure cannot be saved either.
				if time.Since(lastFailure) >= snapshotRetryAfter {
					if err := checkAndRunScheduledBackup(ctx, orch); err != nil {
						lastFailure = time.Now()
					}
				}
				if time.Since(lastPrune) >= time.Hour {
					lastPrune = time.Now()
					pruneSnapshots(ctx, orch, lastPrune)
				}
			}
		}
	}()
}

// snapshotRetryAfter is how long a scheduled snapshot that failed waits before it is tried again.
var snapshotRetryAfter = time.Hour

// BackupScheduleConfig represents the persisted cluster backup_schedule setting.
type BackupScheduleConfig struct {
	Enabled       *bool  `json:"enabled,omitempty"`
	Frequency     string `json:"frequency"` // "hourly", "daily", "weekly", "disabled"
	TimeUTC       string `json:"timeUtc"`   // "HH:MM" in UTC (default "02:00")
	RetentionDays int    `json:"retentionDays"`
	LastBackupAt  string `json:"lastBackupAt"`
}

func parseScheduleTimeUTC(raw string) (int, int) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) == 2 {
		var h, m int
		if _, errH := fmt.Sscanf(parts[0], "%d", &h); errH == nil {
			if _, errM := fmt.Sscanf(parts[1], "%d", &m); errM == nil {
				if h >= 0 && h <= 23 && m >= 0 && m <= 59 {
					return h, m
				}
			}
		}
	}
	return 2, 0 // default 02:00 UTC
}

// shouldRunScheduledBackup evaluates whether an automated cluster backup is due at now (evaluated in UTC).
func shouldRunScheduledBackup(cfg BackupScheduleConfig, now time.Time) bool {
	if cfg.Enabled != nil && !*cfg.Enabled {
		return false
	}

	freq := strings.ToLower(strings.TrimSpace(cfg.Frequency))
	if freq == "" || freq == "disabled" {
		return false
	}

	nowUTC := now.UTC()
	var lastTime time.Time
	hasLast := false
	if strings.TrimSpace(cfg.LastBackupAt) != "" {
		if parsed, err := time.Parse(time.RFC3339, cfg.LastBackupAt); err == nil {
			lastTime = parsed.UTC()
			hasLast = true
		}
	}

	switch freq {
	case "hourly":
		if !hasLast {
			return true
		}
		return nowUTC.Sub(lastTime) >= time.Hour

	case "daily":
		hour, minute := parseScheduleTimeUTC(cfg.TimeUTC)
		todaySlot := time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), hour, minute, 0, 0, time.UTC)
		if nowUTC.Before(todaySlot) {
			return false
		}
		if hasLast && !lastTime.Before(todaySlot) {
			return false
		}
		return true

	case "weekly":
		hour, minute := parseScheduleTimeUTC(cfg.TimeUTC)
		// Anchor weekly slot on Sunday at configured timeUtc.
		sunday := nowUTC.AddDate(0, 0, -int(nowUTC.Weekday()))
		weekSlot := time.Date(sunday.Year(), sunday.Month(), sunday.Day(), hour, minute, 0, 0, time.UTC)
		if nowUTC.Before(weekSlot) {
			return false
		}
		if hasLast && !lastTime.Before(weekSlot) {
			return false
		}
		return true

	default:
		return false
	}
}

// checkAndRunScheduledBackup takes the snapshot that is due, if any, and returns why it failed.
func checkAndRunScheduledBackup(ctx context.Context, orch *orchestrator.Orchestrator) error {
	row, err := orch.Queries().GetSetting(ctx, "backup_schedule")
	if err != nil || row.Value == "" {
		return nil
	}

	var sched BackupScheduleConfig
	if err := json.Unmarshal([]byte(row.Value), &sched); err != nil {
		return nil
	}

	if sched.Enabled != nil && !*sched.Enabled {
		return nil
	}

	if shouldRunScheduledBackup(sched, time.Now().UTC()) {
		log.Printf("[tako-backups] running scheduled %s snapshot...", sched.Frequency)
		if _, err := takeSnapshot(ctx, orch, snapshotScheduled, ""); err != nil {
			log.Printf("[tako-backups] scheduled snapshot failed: %v", err)
			recordSnapshotFailure(ctx, orch, err)
			return err
		}
	}
	return nil
}

// snapshotScrubbedSettingKeys are settings that stay with the running master during a restore.
var snapshotScrubbedSettingKeys = []string{
	snapshotRecipientSetting,
	"s3_buckets",
	"backup_s3_config",
	"s3_config",
	"dns_provider",
	"github_app_config",
	"github_webhook_secret",
	"git_providers",
	"notifications",
	"user_passkeys",
	"user_sessions",
	"user_invites",
}

// scrubSnapshotDB removes credential-bearing settings and strips secret fields from remaining
// JSON settings in the temporary snapshot SQLite database, then runs VACUUM to purge freed pages.
func scrubSnapshotDB(ctx context.Context, dbPath string) error {
	snapDB, err := store.OpenDB(dbPath)
	if err != nil {
		return fmt.Errorf("open temp snapshot db: %w", err)
	}
	defer snapDB.Close()

	placeholders := make([]string, len(snapshotScrubbedSettingKeys))
	args := make([]any, len(snapshotScrubbedSettingKeys))
	for i, k := range snapshotScrubbedSettingKeys {
		placeholders[i] = "?"
		args[i] = k
	}

	deleteQuery := fmt.Sprintf(
		"DELETE FROM cluster_settings WHERE key IN (%s) OR key LIKE 'user_2fa%%' OR key LIKE 'user_sessions%%'",
		strings.Join(placeholders, ","),
	)
	if _, err := snapDB.ExecContext(ctx, deleteQuery, args...); err != nil {
		return fmt.Errorf("delete sensitive settings: %w", err)
	}

	// Login sessions never go into a snapshot, not even as token hashes.
	if _, err := snapDB.ExecContext(ctx, "DELETE FROM user_sessions"); err != nil {
		return fmt.Errorf("delete login sessions: %w", err)
	}

	// A token that is unused here may be spent by the time the snapshot is restored.
	if _, err := snapDB.ExecContext(ctx, "DELETE FROM enrollment_tokens"); err != nil {
		return fmt.Errorf("delete enrollment tokens: %w", err)
	}
	if _, err := snapDB.ExecContext(ctx, "DELETE FROM maintenance_bypass_links"); err != nil {
		return fmt.Errorf("delete maintenance links: %w", err)
	}

	// Scrub any nested secret fields inside remaining cluster_settings JSON blobs (e.g. domain_settings, platform_settings).
	rows, err := snapDB.QueryContext(ctx, "SELECT key, value FROM cluster_settings")
	if err != nil {
		return fmt.Errorf("query remaining settings: %w", err)
	}
	type kv struct {
		key   string
		value string
	}
	var updates []kv
	var deletions []string
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			continue
		}
		if isEncryptedSettingField(k) {
			deletions = append(deletions, k)
			continue
		}
		var parsed any
		if err := json.Unmarshal([]byte(v), &parsed); err != nil {
			continue
		}
		cleaned, changed := scrubSettingSecrets(k, parsed)
		if !changed {
			continue
		}
		if cleanedBytes, err := json.Marshal(cleaned); err == nil {
			updates = append(updates, kv{key: k, value: string(cleanedBytes)})
		}
	}
	_ = rows.Close()

	for _, k := range deletions {
		if _, err := snapDB.ExecContext(ctx, "DELETE FROM cluster_settings WHERE key = ?", k); err != nil {
			return fmt.Errorf("delete sensitive setting %s: %w", k, err)
		}
	}
	for _, u := range updates {
		if _, err := snapDB.ExecContext(ctx, "UPDATE cluster_settings SET value = ? WHERE key = ?", u.value, u.key); err != nil {
			return fmt.Errorf("update scrubbed setting %s: %w", u.key, err)
		}
	}

	// Reclaim freed pages so deleted credential bytes do not linger in the raw SQLite file.
	if _, err := snapDB.ExecContext(ctx, "VACUUM"); err != nil {
		return fmt.Errorf("vacuum scrubbed snapshot db: %w", err)
	}

	return nil
}

// loadS3Buckets reads and transparently decrypts configured S3 buckets from cluster_settings.
func loadS3Buckets(ctx context.Context, orch *orchestrator.Orchestrator) ([]S3BucketConfig, error) {
	row, err := orch.Queries().GetSetting(ctx, "s3_buckets")
	if err != nil || row.Value == "" {
		return nil, nil
	}

	var buckets []S3BucketConfig
	if err := json.Unmarshal([]byte(row.Value), &buckets); err != nil {
		return nil, err
	}

	for i := range buckets {
		if dec, err := security.Decrypt(buckets[i].AccessKeyID); err == nil {
			buckets[i].AccessKeyID = dec
		}
		if dec, err := security.Decrypt(buckets[i].SecretAccessKey); err == nil {
			buckets[i].SecretAccessKey = dec
		}
	}

	return buckets, nil
}

// errS3BucketGone says that a backup names a bucket that is not there any more. No other one takes its place.
var errS3BucketGone = errors.New("the S3 bucket is not configured any more")

// selectTargetS3Bucket returns the named bucket, or nil when it is not configured. Only without a
// name it picks the default one.
func selectTargetS3Bucket(ctx context.Context, orch *orchestrator.Orchestrator, targetBucketIDs ...string) *S3BucketConfig {
	buckets, err := loadS3Buckets(ctx, orch)
	if err != nil || len(buckets) == 0 {
		return nil
	}

	var targetBucket *S3BucketConfig
	if len(targetBucketIDs) > 0 && targetBucketIDs[0] != "" {
		for i := range buckets {
			if buckets[i].ID == targetBucketIDs[0] {
				targetBucket = &buckets[i]
				break
			}
		}
		if targetBucket == nil {
			return nil
		}
	}
	if targetBucket == nil {
		for i := range buckets {
			if buckets[i].IsDefault {
				targetBucket = &buckets[i]
				break
			}
		}
	}
	if targetBucket == nil {
		targetBucket = &buckets[0]
	}

	if targetBucket.Endpoint == "" || targetBucket.Bucket == "" || targetBucket.AccessKeyID == "" || targetBucket.SecretAccessKey == "" {
		return nil
	}
	return targetBucket
}

func signS3Request(req *http.Request, bucket *S3BucketConfig, payloadHash, canonicalQuery string) {
	region := bucket.Region
	if region == "" || region == "auto" {
		region = "us-east-1"
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}

	var canonicalHeaders, signedHeaders string
	if ct := req.Header.Get("Content-Type"); ct != "" && req.Header.Get("Content-Length") != "" {
		canonicalHeaders = fmt.Sprintf(
			"content-length:%s\ncontent-type:%s\nhost:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
			req.Header.Get("Content-Length"), ct, req.URL.Host, payloadHash, amzDate,
		)
		signedHeaders = "content-length;content-type;host;x-amz-content-sha256;x-amz-date"
	} else {
		canonicalHeaders = fmt.Sprintf(
			"host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
			req.URL.Host, payloadHash, amzDate,
		)
		signedHeaders = "host;x-amz-content-sha256;x-amz-date"
	}

	canonicalRequest := fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s", req.Method, canonicalURI, canonicalQuery, canonicalHeaders, signedHeaders, payloadHash)
	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)
	stringToSign := fmt.Sprintf("AWS4-HMAC-SHA256\n%s\n%s\n%s", amzDate, credentialScope, sha256Hex([]byte(canonicalRequest)))

	kDate := hmacSHA256Bytes([]byte("AWS4"+bucket.SecretAccessKey), dateStamp)
	kRegion := hmacSHA256Bytes(kDate, region)
	kService := hmacSHA256Bytes(kRegion, "s3")
	kSigning := hmacSHA256Bytes(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256Bytes(kSigning, stringToSign))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", bucket.AccessKeyID, credentialScope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)
}

type s3ListBucketResult struct {
	Contents []struct {
		Key          string `xml:"Key"`
		LastModified string `xml:"LastModified"`
		ETag         string `xml:"ETag"`
		Size         int64  `xml:"Size"`
	} `xml:"Contents"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

// listS3Page lists one page of the bucket's snapshot archives.
func listS3Page(ctx context.Context, bucket *S3BucketConfig, token string) (s3ListBucketResult, error) {
	var parsed s3ListBucketResult
	params := url.Values{"list-type": {"2"}, "prefix": {snapshotFilePrefix}}
	if token != "" {
		params.Set("continuation-token", token)
	}
	query := params.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reqURL := bucket.objectURL("") + "?" + query
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		return parsed, fmt.Errorf("create s3 list request: %w", err)
	}
	signS3Request(req, bucket, sha256Hex(nil), query)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return parsed, fmt.Errorf("s3 list objects failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyErr, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return parsed, fmt.Errorf("s3 list response %d: %s", resp.StatusCode, string(bodyErr))
	}
	if err := xml.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return parsed, fmt.Errorf("decode s3 list xml: %w", err)
	}
	return parsed, nil
}

func listS3Snapshots(ctx context.Context, bucket *S3BucketConfig) ([]ClusterBackupSnapshot, error) {
	if bucket == nil {
		return nil, nil
	}

	var parsed s3ListBucketResult
	for token := ""; ; {
		page, err := listS3Page(ctx, bucket, token)
		if err != nil {
			return nil, err
		}
		parsed.Contents = append(parsed.Contents, page.Contents...)
		if token = page.NextContinuationToken; !page.IsTruncated || token == "" {
			break
		}
	}

	results := make([]ClusterBackupSnapshot, 0, len(parsed.Contents))
	for _, obj := range parsed.Contents {
		filename := strings.TrimSpace(obj.Key)
		if !isSafeClusterSnapshotFilename(filename) || !strings.HasPrefix(filename, snapshotFilePrefix) {
			continue
		}
		sizeMb := float64(obj.Size) / (1024.0 * 1024.0)
		etag := strings.Trim(strings.TrimSpace(obj.ETag), `"`)
		createdAt := obj.LastModified
		if createdAt == "" {
			createdAt = time.Now().UTC().Format(time.RFC3339)
		}
		results = append(results, ClusterBackupSnapshot{
			ID:        "s3-" + strings.TrimSuffix(filename, ".tar.gz"),
			Filename:  filename,
			Encrypted: encryptedSnapshot(filename),
			SizeBytes: obj.Size,
			SizeMb:    float64(int(sizeMb*100)) / 100,
			Checksum:  etag,
			Status:    "completed",
			Source:    "s3",
			CreatedAt: createdAt,
			Locations: []string{"s3"},
		})
	}

	return results, nil
}

// openSnapshotFromS3 starts the download of an archive. The caller closes it.
func openSnapshotFromS3(ctx context.Context, bucket *S3BucketConfig, filename string) (*http.Response, error) {
	if !isSafeClusterSnapshotFilename(filename) {
		return nil, fmt.Errorf("unsafe snapshot filename: %s", filename)
	}
	return openS3Object(ctx, bucket, filename)
}

// openS3Object starts the download of an object. The caller closes it.
func openS3Object(ctx context.Context, bucket *S3BucketConfig, key string) (*http.Response, error) {
	if bucket == nil {
		return nil, errNoS3Bucket
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bucket.objectURL(key), nil)
	if err != nil {
		return nil, fmt.Errorf("create s3 get request: %w", err)
	}
	signS3Request(req, bucket, sha256Hex(nil), "")

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("s3 get failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyErr, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("s3 get response %d: %s", resp.StatusCode, string(bodyErr))
	}
	return resp, nil
}

func downloadSnapshotFromS3(ctx context.Context, bucket *S3BucketConfig, filename, destPath string) error {
	resp, err := openSnapshotFromS3(ctx, bucket, filename)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	tmpPath := destPath + ".download"
	out, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("create local archive file: %w", err)
	}
	n, err := io.Copy(out, io.LimitReader(resp.Body, maxSnapshotBytes+1))
	if err == nil && n > maxSnapshotBytes {
		err = fmt.Errorf("it is larger than the limit of %d bytes", maxSnapshotBytes)
	}
	if err != nil {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write downloaded archive: %w", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close downloaded archive: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("move downloaded archive into place: %w", err)
	}

	log.Printf("[tako-backups] downloaded %s from S3 bucket %s", filename, bucket.Bucket)
	return nil
}

// errNoS3Bucket says an upload was skipped because no bucket is configured.
var errNoS3Bucket = errors.New("no S3 bucket configured")

func uploadSnapshotToS3(ctx context.Context, orch *orchestrator.Orchestrator, archivePath, key string, targetBucketIDs ...string) error {
	targetBucket := selectTargetS3Bucket(ctx, orch, targetBucketIDs...)
	if targetBucket == nil {
		return errNoS3Bucket
	}

	data, err := os.ReadFile(archivePath)
	if err != nil {
		return fmt.Errorf("read archive: %w", err)
	}

	contentHash := sha256Hex(data)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetBucket.objectURL(key), bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("create put request: %w", err)
	}

	req.Header.Set("Content-Type", snapshotArchiveMediaType(key))
	req.Header.Set("Content-Length", fmt.Sprintf("%d", len(data)))
	signS3Request(req, targetBucket, contentHash, "")

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("s3 put failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		log.Printf("[tako-backups] successfully uploaded %s to S3 bucket %s (%d bytes)", key, targetBucket.Bucket, len(data))
		return nil
	}

	bodyErr, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("s3 response %d: %s", resp.StatusCode, string(bodyErr))
}

func hmacSHA256Bytes(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// escapeS3ObjectKey URI-encodes each path segment of an S3 object key while preserving '/'.
func escapeS3ObjectKey(key string) string {
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	if key == "" {
		return ""
	}
	parts := strings.Split(key, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// generateS3PresignedURL creates an AWS SigV4 query-string presigned URL (PUT or GET)
// compatible with AWS S3, Cloudflare R2, and MinIO.
func generateS3PresignedURL(bucket *S3BucketConfig, method, objectKey string, expires time.Duration) (string, error) {
	if bucket == nil || bucket.Endpoint == "" || bucket.Bucket == "" || bucket.AccessKeyID == "" || bucket.SecretAccessKey == "" {
		return "", fmt.Errorf("incomplete S3 bucket configuration")
	}
	region := bucket.Region
	if region == "" || region == "auto" {
		region = "us-east-1"
	}
	expSec := int(expires.Seconds())
	if expSec <= 0 {
		expSec = 900
	}
	if expSec > 604800 {
		expSec = 604800
	}

	rawURL := bucket.objectURL(objectKey)
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse presigned URL: %w", err)
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)
	credential := fmt.Sprintf("%s/%s", bucket.AccessKeyID, credentialScope)

	// Canonical query parameters MUST be sorted by parameter name and RFC3986-encoded.
	canonicalQuery := strings.Join([]string{
		"X-Amz-Algorithm=AWS4-HMAC-SHA256",
		"X-Amz-Credential=" + url.QueryEscape(credential),
		"X-Amz-Date=" + amzDate,
		fmt.Sprintf("X-Amz-Expires=%d", expSec),
		"X-Amz-SignedHeaders=host",
	}, "&")

	canonicalURI := parsedURL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalHeaders := fmt.Sprintf("host:%s\n", parsedURL.Host)
	canonicalRequest := fmt.Sprintf("%s\n%s\n%s\n%s\nhost\nUNSIGNED-PAYLOAD", method, canonicalURI, canonicalQuery, canonicalHeaders)
	stringToSign := fmt.Sprintf("AWS4-HMAC-SHA256\n%s\n%s\n%s", amzDate, credentialScope, sha256Hex([]byte(canonicalRequest)))

	kDate := hmacSHA256Bytes([]byte("AWS4"+bucket.SecretAccessKey), dateStamp)
	kRegion := hmacSHA256Bytes(kDate, region)
	kService := hmacSHA256Bytes(kRegion, "s3")
	kSigning := hmacSHA256Bytes(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256Bytes(kSigning, stringToSign))

	return fmt.Sprintf("%s?%s&X-Amz-Signature=%s", rawURL, canonicalQuery, signature), nil
}

// deleteS3Object deletes a single object from the configured S3/R2 bucket.
func deleteS3Object(ctx context.Context, bucket *S3BucketConfig, objectKey string) error {
	if strings.TrimSpace(objectKey) == "" {
		return nil
	}
	if bucket == nil {
		return errS3BucketGone
	}
	reqURL := bucket.objectURL(objectKey)

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodDelete, reqURL, nil)
	if err != nil {
		return err
	}
	signS3Request(req, bucket, sha256Hex(nil), "")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	bodyErr, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return fmt.Errorf("s3 delete response %d: %s", resp.StatusCode, string(bodyErr))
}
