package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

const (
	snapshotManual    = "manual"
	snapshotScheduled = "scheduled"
	snapshotPreUpdate = "pre_update"

	snapshotFilePrefix = "tako-cluster-snapshot-"

	defaultSnapshotRetentionDays = 30
	// minKeptSnapshots survive retention whatever their age, so a schedule that has been off for
	// long does not cost the last backups.
	minKeptSnapshots = 3
)

// snapshotCatalogMu guards the read-change-write of the catalog, which is one JSON setting.
var snapshotCatalogMu sync.Mutex

func updateSnapshotCatalog(ctx context.Context, orch *orchestrator.Orchestrator, change func([]ClusterBackupSnapshot) []ClusterBackupSnapshot) {
	snapshotCatalogMu.Lock()
	defer snapshotCatalogMu.Unlock()
	list := change(listStoredSnapshots(ctx, orch))
	for i := range list {
		list[i].Locations, list[i].Locked = nil, ""
	}
	data, err := json.Marshal(list)
	if err != nil {
		return
	}
	if _, err := orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "cluster_backup_snapshots", Value: string(data)}); err != nil {
		log.Printf("[tako-backups] failed to save the snapshot catalog: %v", err)
	}
}

func listStoredSnapshots(ctx context.Context, orch *orchestrator.Orchestrator) []ClusterBackupSnapshot {
	row, err := orch.Queries().GetSetting(ctx, "cluster_backup_snapshots")
	if err == nil && row.Value != "" {
		var list []ClusterBackupSnapshot
		if err := json.Unmarshal([]byte(row.Value), &list); err == nil {
			return list
		}
	}
	return []ClusterBackupSnapshot{}
}

// snapshotBucket is the bucket holding the snapshot's copy: the one it was uploaded to, or the
// default for a snapshot that predates that record.
func snapshotBucket(ctx context.Context, orch *orchestrator.Orchestrator, s ClusterBackupSnapshot) *S3BucketConfig {
	return selectTargetS3Bucket(ctx, orch, s.S3BucketID)
}

// listAllSnapshots merges the catalog with what is in the default bucket, newest first. The error
// says the bucket could not be read, in which case S3 copies are taken from the catalog.
func listAllSnapshots(ctx context.Context, orch *orchestrator.Orchestrator) ([]ClusterBackupSnapshot, error) {
	bucket := selectTargetS3Bucket(ctx, orch)
	remote, listErr := listS3Snapshots(ctx, bucket)
	if listErr != nil {
		log.Printf("[tako-backups] warning: failed to list remote S3 snapshots: %v", listErr)
	}
	inBucket := map[string]bool{}
	for _, r := range remote {
		inBucket[r.Filename] = true
	}
	buckets, _ := loadS3Buckets(ctx, orch)

	merged := listStoredSnapshots(ctx, orch)
	seen := map[string]bool{}
	for i := range merged {
		s := &merged[i]
		seen[s.Filename] = true
		s.Encrypted = encryptedSnapshot(s.Filename)
		if s.Source == "" {
			s.Source = "local"
		}
		s.Locations = nil
		if hasLocalCopy(*s) {
			s.Locations = append(s.Locations, "local")
		}
		recorded := s.S3BucketID != "" && slices.ContainsFunc(buckets, func(b S3BucketConfig) bool { return b.ID == s.S3BucketID })
		listed := bucket != nil && listErr == nil && (s.S3BucketID == "" || s.S3BucketID == bucket.ID)
		if inBucket[s.Filename] || (recorded && !listed) {
			s.Locations = append(s.Locations, "s3")
			s.S3Error = ""
		}
	}
	for _, r := range remote {
		if !seen[r.Filename] {
			merged = append(merged, r)
		}
	}
	sort.SliceStable(merged, func(i, j int) bool { return snapshotTime(merged[i]).After(snapshotTime(merged[j])) })
	return merged, listErr
}

// warningHeader tells what is missing from an answer that is otherwise fine. The snapshot list is a
// bare array, so its body has no place for it.
const warningHeader = "X-Tako-Warning"

// unreadableBucket words a listing error for clients, without the bucket's address or S3's XML.
func unreadableBucket(err error) string {
	var transport *url.Error
	if errors.As(err, &transport) {
		err = transport.Err
	}
	reason, _, _ := strings.Cut(err.Error(), ": <")
	return "The S3 bucket could not be read, so snapshots that are only there are missing: " + reason
}

func snapshotTime(s ClusterBackupSnapshot) time.Time {
	t, _ := time.Parse(time.RFC3339, s.CreatedAt)
	return t
}

// lockSnapshots marks the snapshots that must not be deleted. list is newest first.
func lockSnapshots(list []ClusterBackupSnapshot) {
	updating := runningUpdateSnapshot()
	for i := range list {
		if updating != "" && list[i].ID == updating {
			list[i].Locked = "The update that is running may roll back to it."
		}
	}
	for i := range list {
		if len(list[i].Locations) > 0 {
			if list[i].Locked == "" {
				list[i].Locked = "It is the newest snapshot. Take another one first."
			}
			return
		}
	}
}

// runningUpdateSnapshot returns the snapshot taken for the update in progress, or "".
func runningUpdateSnapshot() string {
	dir := otaDataDir()
	if dir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, "ota-run.json"))
	if err != nil {
		return ""
	}
	var run OTARun
	if json.Unmarshal(b, &run) != nil || run.State != "running" {
		return ""
	}
	return run.SnapshotID
}

// deleteSnapshotCopies removes every copy of s and names the ones that are still there. The catalog
// entry goes only when no copy is left, so nothing becomes invisible.
func deleteSnapshotCopies(ctx context.Context, orch *orchestrator.Orchestrator, s ClusterBackupSnapshot) error {
	if !isSafeClusterSnapshotFilename(s.Filename) {
		return fmt.Errorf("invalid snapshot filename: %s", s.Filename)
	}
	var failed []error
	for _, location := range s.Locations {
		var err error
		if location == "s3" {
			err = deleteS3Object(ctx, snapshotBucket(ctx, orch, s), s.Filename)
		} else if err = os.Remove(filepath.Join(getBackupDir(), s.Filename)); os.IsNotExist(err) {
			err = nil
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("the %s copy could not be deleted: %w", map[string]string{"s3": "S3", "local": "local"}[location], err))
		}
	}
	if err := errors.Join(failed...); err != nil {
		return err
	}
	updateSnapshotCatalog(ctx, orch, func(list []ClusterBackupSnapshot) []ClusterBackupSnapshot {
		return slices.DeleteFunc(list, func(e ClusterBackupSnapshot) bool { return e.Filename == s.Filename })
	})
	return nil
}

// snapshotRetentionDays is the retention in effect. It does not depend on the schedule being on.
func snapshotRetentionDays(ctx context.Context, orch *orchestrator.Orchestrator) int {
	var sched BackupScheduleConfig
	if row, err := orch.Queries().GetSetting(ctx, "backup_schedule"); err == nil {
		_ = json.Unmarshal([]byte(row.Value), &sched)
	}
	if sched.RetentionDays <= 0 {
		return defaultSnapshotRetentionDays
	}
	return sched.RetentionDays
}

// pruneSnapshots deletes snapshots past the retention, S3 copies included. It leaves alone the
// newest few, pinned ones, and archives in the bucket that this server has no record of, since
// another cluster may share it.
func pruneSnapshots(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) {
	adoptLocalSnapshots(ctx, orch)
	list, err := listAllSnapshots(ctx, orch)
	if err != nil {
		return // without the listing a copy could be missed; the next run tries again
	}
	lockSnapshots(list)
	known := map[string]bool{}
	for _, s := range listStoredSnapshots(ctx, orch) {
		known[s.Filename] = true
	}
	days := snapshotRetentionDays(ctx, orch)
	cutoff := now.AddDate(0, 0, -days)
	kept := 0
	for _, s := range list {
		if len(s.Locations) > 0 && known[s.Filename] && kept < minKeptSnapshots {
			kept++
			continue
		}
		created := snapshotTime(s)
		if !known[s.Filename] || s.Pinned || s.Locked != "" || created.IsZero() || !created.Before(cutoff) {
			continue
		}
		if err := deleteSnapshotCopies(ctx, orch, s); err != nil {
			log.Printf("[tako-backups] retention: %s: %v", s.Filename, err)
			continue
		}
		_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
			Action: "prune_backup_snapshot", TargetType: "cluster", TargetID: s.ID, TargetName: s.Filename,
			Metadata: map[string]any{"locations": s.Locations, "retentionDays": days},
		})
	}
}

// adoptLocalSnapshots adds archives on this server's disk that the catalog lost, so they show up
// and age out. Older versions dropped entries past the fiftieth and left their files behind.
func adoptLocalSnapshots(ctx context.Context, orch *orchestrator.Orchestrator) {
	paths, _ := filepath.Glob(filepath.Join(getBackupDir(), snapshotFilePrefix+"*.tar.gz*"))
	known := map[string]bool{}
	for _, s := range listStoredSnapshots(ctx, orch) {
		known[s.Filename] = true
	}
	var found []ClusterBackupSnapshot
	for _, path := range paths {
		name := filepath.Base(path)
		if !isSafeClusterSnapshotFilename(name) {
			continue
		}
		stamp := strings.TrimSuffix(strings.TrimPrefix(name, snapshotFilePrefix), snapshotArchiveSuffix(name))
		created, err := time.Parse("2006-01-02-150405", stamp)
		// A file this young may belong to a snapshot that is still being written.
		if known[name] || err != nil || time.Since(created) < time.Hour {
			continue
		}
		fi, err := os.Stat(path)
		if err != nil {
			continue
		}
		id := "local-" + stamp
		if encryptedSnapshot(name) {
			id += ".age"
		}
		found = append(found, ClusterBackupSnapshot{
			ID: id, Filename: name, SizeBytes: fi.Size(),
			SizeMb: float64(fi.Size()*100/(1024*1024)) / 100, Status: "completed",
			CreatedAt: created.Format(time.RFC3339),
		})
	}
	if len(found) > 0 {
		updateSnapshotCatalog(ctx, orch, func(list []ClusterBackupSnapshot) []ClusterBackupSnapshot { return append(list, found...) })
	}
}

// findSnapshot answers itself when the snapshot in the URL does not exist, or may be in a bucket that
// cannot be read.
func findSnapshot(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator) (ClusterBackupSnapshot, bool) {
	list, listErr := listAllSnapshots(r.Context(), orch)
	lockSnapshots(list)
	for _, s := range list {
		if s.ID == chi.URLParam(r, "id") {
			return s, true
		}
	}
	if listErr != nil {
		RespondError(w, http.StatusBadGateway, unreadableBucket(listErr))
		return ClusterBackupSnapshot{}, false
	}
	RespondError(w, http.StatusNotFound, "snapshot not found")
	return ClusterBackupSnapshot{}, false
}

func handlePinSnapshot(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Pinned *bool `json:"pinned"`
		}
		if err := DecodeJSON(r, &req); err != nil || req.Pinned == nil {
			RespondError(w, http.StatusBadRequest, "pinned is required")
			return
		}
		snap, ok := findSnapshot(w, r, orch)
		if !ok {
			return
		}
		snap.Pinned = *req.Pinned
		updateSnapshotCatalog(r.Context(), orch, func(list []ClusterBackupSnapshot) []ClusterBackupSnapshot {
			for i := range list {
				if list[i].Filename == snap.Filename {
					list[i].Pinned = snap.Pinned
					return list
				}
			}
			return append(list, snap) // known only from the bucket until now
		})
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "pin_backup_snapshot", TargetType: "cluster", TargetID: snap.ID, TargetName: snap.Filename,
			Metadata: map[string]any{"pinned": snap.Pinned},
		})
		RespondJSON(w, http.StatusOK, snap)
	}
}

func handleDeleteSnapshot(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		snap, ok := findSnapshot(w, r, orch)
		if !ok {
			return
		}
		if snap.Locked != "" {
			RespondError(w, http.StatusConflict, "This snapshot cannot be deleted. "+snap.Locked)
			return
		}
		err := deleteSnapshotCopies(r.Context(), orch, snap)
		meta := map[string]any{"locations": snap.Locations, "sizeMb": snap.SizeMb}
		if err != nil {
			meta["error"] = err.Error()
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "delete_backup_snapshot", TargetType: "cluster", TargetID: snap.ID, TargetName: snap.Filename, Metadata: meta,
		})
		if err != nil {
			RespondError(w, http.StatusBadGateway, "Not fully deleted: "+err.Error())
			return
		}
		RespondNoContent(w)
	}
}

// handleDownloadSnapshot streams the archive through the server, from S3 when there is no local copy.
func handleDownloadSnapshot(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		snap, ok := findSnapshot(w, r, orch)
		if !ok {
			return
		}
		if !isSafeClusterSnapshotFilename(snap.Filename) || len(snap.Locations) == 0 {
			RespondError(w, http.StatusNotFound, "no copy of this snapshot is left")
			return
		}
		var body io.ReadCloser
		var size int64
		if snap.Locations[0] == "local" {
			f, err := os.Open(filepath.Join(getBackupDir(), snap.Filename))
			if err != nil {
				RespondError(w, http.StatusInternalServerError, "could not open the snapshot")
				return
			}
			if fi, err := f.Stat(); err == nil {
				size = fi.Size()
			}
			body = f
		} else {
			resp, err := openSnapshotFromS3(r.Context(), snapshotBucket(r.Context(), orch, snap), snap.Filename)
			if err != nil {
				RespondError(w, http.StatusBadGateway, "could not read the snapshot from S3: "+err.Error())
				return
			}
			body, size = resp.Body, resp.ContentLength
		}
		defer body.Close()

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "download_backup_snapshot", TargetType: "cluster", TargetID: snap.ID, TargetName: snap.Filename,
			Metadata: map[string]any{"from": snap.Locations[0]},
		})
		w.Header().Set("Content-Type", snapshotArchiveMediaType(snap.Filename))
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", snap.Filename))
		w.Header().Set("Cache-Control", "no-store")
		if size > 0 {
			w.Header().Set("Content-Length", fmt.Sprint(size))
		}
		if _, err := io.Copy(w, body); err != nil {
			log.Printf("[tako-backups] download of %s stopped: %v", snap.Filename, err)
		}
	}
}

// currentSettings is what cluster_settings holds before a restore.
type currentSettings map[string]string

func currentCredentials(ctx context.Context, orch *orchestrator.Orchestrator) (currentSettings, error) {
	rows, err := orch.DB().QueryContext(ctx, "SELECT key, value FROM cluster_settings")
	if err != nil {
		return nil, fmt.Errorf("failed to read the current settings: %w", err)
	}
	defer rows.Close()
	current := currentSettings{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("failed to read the current settings: %w", err)
		}
		current[key] = value
	}
	return current, rows.Err()
}

// putBack returns what scrubSnapshotDB leaves out of every snapshot to the restored settings: a
// restore would delete it otherwise, and nothing could bring it back.
func (c currentSettings) putBack(ctx context.Context, tx *sql.Tx) error {
	for key, value := range c {
		if isScrubbedSetting(key) {
			if _, err := tx.ExecContext(ctx, `INSERT INTO main.cluster_settings (key, value) VALUES (?, ?)
				ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
				return err
			}
			continue
		}
		var before, after any
		if json.Unmarshal([]byte(value), &before) != nil {
			continue
		}
		if _, hasSecrets := scrubSettingSecrets(key, before); !hasSecrets {
			continue
		}
		var restored string
		err := tx.QueryRowContext(ctx, "SELECT value FROM main.cluster_settings WHERE key = ?", key).Scan(&restored)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && json.Unmarshal([]byte(restored), &after) != nil) {
			continue
		}
		if err != nil {
			return err
		}
		merged, err := json.Marshal(withSecretsOf(after, before))
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE main.cluster_settings SET value = ? WHERE key = ?", string(merged), key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func isScrubbedSetting(key string) bool {
	return slices.Contains(snapshotScrubbedSettingKeys, key) || strings.HasPrefix(key, "user_2fa") ||
		strings.HasPrefix(key, "user_sessions") || isEncryptedSettingField(key)
}

// withSecretsOf adds the secret fields of current to restored, which has none. The items of a list
// belong together when they have the same id.
func withSecretsOf(restored, current any) any {
	switch now := current.(type) {
	case map[string]any:
		then, ok := restored.(map[string]any)
		if !ok {
			return restored
		}
		for k, v := range now {
			if _, there := then[k]; isEncryptedSettingField(k) && !there {
				then[k] = v
			} else if there {
				then[k] = withSecretsOf(then[k], v)
			}
		}
	case []any:
		then, _ := restored.([]any)
		for i := range then {
			item, ok := then[i].(map[string]any)
			if !ok || item["id"] == nil {
				continue
			}
			for _, v := range now {
				if other, ok := v.(map[string]any); ok && other["id"] == item["id"] {
					then[i] = withSecretsOf(item, other)
				}
			}
		}
	}
	return restored
}

// keepNodes remembers the nodes before a restore, and returns what puts them back after it. A node
// proves itself with a certificate that changes, so an older one in the snapshot would lock it out, and
// would let a removed node in again. A master with another certificate authority is a fresh one: it
// takes the nodes of the snapshot.
func keepNodes(ctx context.Context, tx *sql.Tx) (func() error, error) {
	none := func() error { return nil }
	if !sqliteTableExists(ctx, tx, "backup_db", "pki_authority") {
		return none, nil
	}
	backupColumns, err := sqliteTableColumns(ctx, tx, "backup_db", "pki_authority")
	if err != nil {
		return nil, err
	}
	lineage := "b.ca_cert_pem"
	if slices.Contains(backupColumns, "original_ca_cert_pem") {
		lineage = "COALESCE(NULLIF(b.original_ca_cert_pem, ''), b.ca_cert_pem)"
	}
	var same bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM main.pki_authority m JOIN backup_db.pki_authority b
		ON COALESCE(NULLIF(m.original_ca_cert_pem, ''), m.ca_cert_pem) = `+lineage+`)`).Scan(&same); err != nil || !same {
		return none, err
	}
	columns, err := sqliteTableColumns(ctx, tx, "main", "nodes")
	if err != nil {
		return none, err
	}
	for i, column := range columns {
		columns[i] = quoteSQLiteIdent(column)
	}
	list := strings.Join(columns, ", ")
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE kept_nodes AS SELECT * FROM main.nodes;
		CREATE TEMP TABLE kept_pki AS SELECT * FROM main.pki_authority;
		CREATE TEMP TABLE kept_rotation_nodes AS SELECT * FROM main.pki_rotation_nodes`); err != nil {
		return none, err
	}
	return func() error {
		// A removed node only comes back when a restored service is on it, and without a certificate.
		_, err := tx.ExecContext(ctx, `
			UPDATE main.nodes SET (`+list+`) = (SELECT `+list+` FROM kept_nodes k WHERE k.id = main.nodes.id) WHERE id IN (SELECT id FROM kept_nodes);
			DELETE FROM main.nodes WHERE id NOT IN (SELECT id FROM kept_nodes) AND id NOT IN (SELECT node_id FROM main.services);
			UPDATE main.nodes SET cert_serial = '', cert_previous = '', status = 'offline' WHERE id NOT IN (SELECT id FROM kept_nodes);
			INSERT INTO main.nodes (`+list+`) SELECT `+list+` FROM kept_nodes WHERE id NOT IN (SELECT id FROM main.nodes);
			DELETE FROM main.pki_authority;
			INSERT INTO main.pki_authority SELECT * FROM kept_pki;
			DELETE FROM main.pki_rotation_nodes;
			INSERT INTO main.pki_rotation_nodes SELECT * FROM kept_rotation_nodes;
			DROP TABLE kept_nodes;
			DROP TABLE kept_pki;
			DROP TABLE kept_rotation_nodes`)
		return err
	}, nil
}
