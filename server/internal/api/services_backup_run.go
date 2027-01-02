package api

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

const (
	serviceBackupTimeout        = 10 * time.Minute
	defaultServiceRetentionDays = 14
)

var errServiceBackupRunning = errors.New("a backup of this plan is already running")

// servicePlansMu guards the read-change-write of the stored plans.
var servicePlansMu sync.Mutex

type serviceBackupResult struct {
	Filename     string
	SizeBytes    int64
	Checksum     string
	DatabaseType string
	HasDump      bool
	BucketID     string // where the S3 copy is, empty without one
	Key          string // of the S3 copy
	CopyError    error  // why there is no S3 copy, nil when none was asked for
	StartedAt    time.Time
}

// runServiceBackup takes a backup and records how it ended. With a planID the outcome also counts for
// that plan: its status, its alerts and its retention.
func runServiceBackup(ctx context.Context, orch *orchestrator.Orchestrator, srv db.Service, cfg ServiceBackupConfig, planID string) (serviceBackupResult, error) {
	started := time.Now().UTC().Truncate(time.Second)
	id := "sb-" + randomHexID(8)
	res := serviceBackupResult{
		StartedAt: started,
		Filename:  fmt.Sprintf("service-%s-%s-%s.tar.gz", srv.Slug, started.Format("20060102-150405"), randomHexID(3)),
	}
	inserted, err := orch.DB().ExecContext(ctx, `
		INSERT INTO service_backups (id, service_id, plan_id, filename, started_at)
		SELECT ?, ?, ?, ?, ?
		WHERE ? = '' OR NOT EXISTS (SELECT 1 FROM service_backups WHERE service_id = ? AND plan_id = ? AND status = 'running')`,
		id, srv.ID, planID, res.Filename, started.Format(time.RFC3339), planID, srv.ID, planID)
	if err != nil {
		return res, fmt.Errorf("could not record the backup: %w", err)
	}
	if n, err := inserted.RowsAffected(); err != nil || n == 0 {
		return res, errors.Join(errServiceBackupRunning, err)
	}

	backupErr := takeServiceBackup(ctx, orch, srv, cfg, planID, &res)

	// Whatever ended the backup, the outcome has to be recorded.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	cause := errors.Join(backupErr, res.CopyError)
	recordErr := finishServiceBackup(ctx, orch, id, srv.ID, planID, res, backupErr == nil, cause)

	meta := map[string]any{"backupPlan": cfg.Name, "container": cfg.TargetContainer}
	if backupErr != nil {
		meta["error"] = backupErr.Error()
	} else {
		meta["filename"], meta["sizeBytes"] = res.Filename, res.SizeBytes
		meta["destinationBucketId"], meta["s3Synced"] = cfg.DestinationBucketID, res.BucketID != ""
	}
	_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
		Action: "create_service_backup", TargetType: "service", TargetID: srv.ID, TargetName: srv.Name, Metadata: meta,
	})
	if backupErr != nil {
		return res, backupErr
	}
	if recordErr != nil {
		return res, recordErr
	}
	if planID != "" {
		pruneServiceBackups(ctx, orch, srv.ID, cfg, time.Now().UTC())
	}
	return res, nil
}

// takeServiceBackup writes the archive and uploads it.
func takeServiceBackup(ctx context.Context, orch *orchestrator.Orchestrator, srv db.Service, cfg ServiceBackupConfig, planID string, res *serviceBackupResult) error {
	domains, err := orch.Queries().ListServiceDomains(ctx, srv.ID)
	if err != nil {
		return fmt.Errorf("could not read the domains: %w", err)
	}
	envVars, err := orch.Queries().ListServiceEnvVars(ctx, srv.ID)
	if err != nil {
		return fmt.Errorf("could not read the environment variables: %w", err)
	}

	dbType, err := backupDatabaseType(cfg, srv, envVars)
	if err != nil {
		return err
	}
	if dbType == "none" && planID != "" && !strings.EqualFold(cfg.DatabaseType, "none") {
		return fmt.Errorf("no database was recognised in %s, choose the dump type in the backup plan", cfg.TargetContainer)
	}
	res.DatabaseType = dbType

	var dump []byte
	var dumpName string
	if dbType != "none" {
		if dump, dumpName, err = performDatabaseDump(ctx, orch, srv.NodeID, cfg.TargetContainer, dbType, cfg.DatabaseName, cfg.DatabaseUser, envVars); err != nil {
			return err
		}
		res.HasDump = true
	}

	manifest, err := json.MarshalIndent(map[string]any{
		"service":      srv,
		"domains":      domains,
		"envVars":      envVars,
		"backupAt":     res.StartedAt.Format(time.RFC3339),
		"version":      "1.0",
		"backupPlan":   cfg.Name,
		"databaseType": dbType,
		"hasDbDump":    res.HasDump,
		"dbDumpFile":   dumpName,
		"container":    cfg.TargetContainer,
		"databaseName": cfg.DatabaseName,
		"databaseUser": cfg.DatabaseUser,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("could not write the service metadata: %w", err)
	}
	entries := []archiveEntry{{"service-manifest.json", int64(len(manifest)), bytes.NewReader(manifest)}}
	if res.HasDump {
		entries = append(entries, archiveEntry{dumpName, int64(len(dump)), bytes.NewReader(dump)})
	}
	path := filepath.Join(getBackupDir(), res.Filename)
	if err := writeTarGz(path, res.StartedAt, entries...); err != nil {
		return fmt.Errorf("could not write the archive: %w", err)
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("could not read the archive back: %w", err)
	}
	res.SizeBytes, res.Checksum = int64(len(archive)), sha256Hex(archive)

	bucket := selectTargetS3Bucket(ctx, orch, cfg.DestinationBucketID)
	switch {
	case bucket != nil:
		key := cmp.Or(sanitizeS3Prefix(cfg.Prefix), sanitizeS3Prefix(defaultServiceBackupPrefix(srv))) + "/" + res.Filename
		if res.CopyError = uploadSnapshotToS3(ctx, orch, path, key, bucket.ID); res.CopyError == nil {
			res.BucketID, res.Key = bucket.ID, key
		}
	case cfg.DestinationBucketID != "":
		res.CopyError = errors.New("the S3 bucket of the backup plan is not configured any more")
	}
	return nil
}

// finishServiceBackup records the end of a run, and in the plan as it is stored now.
func finishServiceBackup(ctx context.Context, orch *orchestrator.Orchestrator, id, serviceID, planID string, res serviceBackupResult, ok bool, cause error) error {
	status, planStatus, message := "completed", "completed", ""
	if res.BucketID == "" {
		planStatus = "local_only"
	}
	if !ok {
		status, planStatus = "failed", "failed"
	}
	if cause != nil {
		message = cause.Error()
	}
	if _, err := orch.DB().ExecContext(ctx, `
		UPDATE service_backups
		SET status = ?, error_message = ?, s3_bucket_id = ?, s3_key = ?, size_bytes = ?, checksum = ?, completed_at = ?
		WHERE id = ?`, status, message, res.BucketID, res.Key, res.SizeBytes, res.Checksum, time.Now().UTC().Format(time.RFC3339), id); err != nil {
		return fmt.Errorf("could not record the backup: %w", err)
	}
	if planID == "" {
		return nil
	}
	return changeServiceBackupPlan(ctx, orch, serviceID, planID, func(p *ServiceBackupConfig) {
		p.LastBackupAt, p.LastBackupStatus = res.StartedAt.Format(time.RFC3339), planStatus
	})
}

// changeServiceBackupPlan changes one stored plan. A plan that was deleted meanwhile stays deleted.
func changeServiceBackupPlan(ctx context.Context, orch *orchestrator.Orchestrator, serviceID, planID string, change func(*ServiceBackupConfig)) error {
	servicePlansMu.Lock()
	defer servicePlansMu.Unlock()
	plans, err := loadServiceBackupConfigs(ctx, orch, serviceID)
	if err != nil {
		return err
	}
	for i := range plans {
		if plans[i].ID == planID {
			change(&plans[i])
			return saveServiceBackupConfigs(ctx, orch, serviceID, plans)
		}
	}
	return nil
}

func saveServiceBackupConfigs(ctx context.Context, orch *orchestrator.Orchestrator, serviceID string, plans []ServiceBackupConfig) error {
	data, err := json.Marshal(plans)
	if err == nil {
		_, err = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "service_backup_" + serviceID, Value: string(data)})
	}
	if err != nil {
		return fmt.Errorf("could not save the backup plans: %w", err)
	}
	return nil
}

// pruneServiceBackups deletes the archives of a plan that are past its retention. The newest one
// stays, so a plan that keeps failing does not lose its last good backup.
func pruneServiceBackups(ctx context.Context, orch *orchestrator.Orchestrator, serviceID string, cfg ServiceBackupConfig, now time.Time) {
	days := cfg.RetentionDays
	if days <= 0 {
		days = defaultServiceRetentionDays
	}
	cutoff := now.AddDate(0, 0, -days).Format(time.RFC3339)
	rows, err := orch.DB().QueryContext(ctx, `
		SELECT id, filename, s3_bucket_id, s3_key FROM service_backups
		WHERE service_id = ?1 AND plan_id = ?2 AND status != 'running' AND started_at < ?3
		  AND rowid IS NOT (SELECT MAX(rowid) FROM service_backups WHERE service_id = ?1 AND plan_id = ?2 AND status = 'completed')`,
		serviceID, cfg.ID, cutoff)
	if err != nil {
		log.Printf("[tako-service-backups] retention of %s: %v", serviceID, err)
		return
	}
	type archive struct{ id, filename, bucket, key string }
	var old []archive
	for rows.Next() {
		var a archive
		if err = rows.Scan(&a.id, &a.filename, &a.bucket, &a.key); err != nil {
			break
		}
		old = append(old, a)
	}
	if err := errors.Join(err, rows.Err(), rows.Close()); err != nil {
		log.Printf("[tako-service-backups] retention of %s: %v", serviceID, err)
		return
	}
	for _, a := range old {
		// The record stays until every copy is gone, so the next run tries again.
		if err := deleteServiceBackup(ctx, orch, a.filename, a.bucket, a.key); err != nil {
			log.Printf("[tako-service-backups] retention: %s: %v", a.filename, err)
			continue
		}
		if _, err := orch.DB().ExecContext(ctx, "DELETE FROM service_backups WHERE id = ?", a.id); err != nil {
			log.Printf("[tako-service-backups] retention: %s: %v", a.filename, err)
		}
	}
}

func deleteServiceBackup(ctx context.Context, orch *orchestrator.Orchestrator, filename, bucketID, key string) error {
	if !isSafeSnapshotFilename(filename) {
		return errors.New("unsafe file name")
	}
	if err := os.Remove(filepath.Join(getBackupDir(), filename)); err != nil && !os.IsNotExist(err) {
		return err
	}
	if bucketID == "" {
		return nil
	}
	bucket := selectTargetS3Bucket(ctx, orch, bucketID)
	if bucket == nil {
		return errors.New("the S3 bucket holding the copy is not configured any more")
	}
	return deleteS3Object(ctx, bucket, cmp.Or(key, filename))
}

type serviceBackupScheduler struct {
	orch    *orchestrator.Orchestrator
	checked time.Time
	due     map[[2]string]bool // service and plan, kept until the node is connected
	pruned  time.Time
}

// StartServiceBackupScheduler runs the enabled database backup plans on their schedule and applies
// their retention.
func StartServiceBackupScheduler(ctx context.Context, orch *orchestrator.Orchestrator, checkInterval time.Duration) {
	failInterruptedServiceBackups(ctx, orch)
	failInterruptedServiceRestores(ctx, orch)
	s := &serviceBackupScheduler{orch: orch, due: map[[2]string]bool{}}
	go func() {
		ticker := time.NewTicker(checkInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				s.run(ctx, now.UTC())
			}
		}
	}()
}

// run starts the plans that came due since the last check. The first check looks back to the last
// backup, which catches up on what was missed while this server was off.
func (s *serviceBackupScheduler) run(ctx context.Context, now time.Time) {
	services, err := servicesWithBackupPlans(ctx, s.orch)
	if err != nil {
		log.Printf("[tako-service-backups] could not read the backup plans: %v", err)
		return // checked stays, so the next run looks at these minutes again
	}
	prune := now.Sub(s.pruned) >= time.Hour
	for _, srv := range services {
		plans, err := loadServiceBackupConfigs(ctx, s.orch, srv.ID)
		if err != nil {
			log.Printf("[tako-service-backups] service %s: %v", srv.Name, err)
			continue
		}
		for _, p := range plans {
			if prune {
				pruneServiceBackups(ctx, s.orch, srv.ID, p, now)
			}
			key := [2]string{srv.ID, p.ID}
			if !p.Enabled {
				delete(s.due, key)
				continue
			}
			if p.UpdatedAt == "" { // saved by a version without schedules, which starts now
				if err := changeServiceBackupPlan(ctx, s.orch, srv.ID, p.ID, func(c *ServiceBackupConfig) { c.UpdatedAt = now.Format(time.RFC3339) }); err != nil {
					log.Printf("[tako-service-backups] service %s: %v", srv.Name, err)
				}
				continue
			}
			since, _ := time.Parse(time.RFC3339, max(p.UpdatedAt, p.LastBackupAt))
			if s.checked.After(since) {
				since = s.checked
			}
			if cronMatchedBetween(p.CronSchedule, since, now) {
				s.due[key] = true
			}
			if !s.due[key] || s.orch.GetAgentSession(srv.NodeID) == nil {
				continue
			}
			delete(s.due, key)
			go func() {
				runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), serviceBackupTimeout)
				defer cancel()
				if _, err := runServiceBackup(runCtx, s.orch, srv, p, p.ID); err != nil {
					log.Printf("[tako-service-backups] scheduled backup %q of service %s: %v", p.Name, srv.Name, err)
				}
			}()
		}
	}
	s.checked = now
	if prune {
		s.pruned = now
	}
}

func servicesWithBackupPlans(ctx context.Context, orch *orchestrator.Orchestrator) ([]db.Service, error) {
	rows, err := orch.DB().QueryContext(ctx, `
		SELECT s.id FROM services s JOIN cluster_settings c ON c.key = 'service_backup_' || s.id ORDER BY s.name, s.id`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			break
		}
		ids = append(ids, id)
	}
	if err := errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	var services []db.Service
	for _, id := range ids {
		srv, err := orch.Queries().GetServiceByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return nil, err
		}
		services = append(services, srv)
	}
	return services, nil
}

// failInterruptedServiceBackups ends the runs nothing is waiting for any more, after a restart of this
// server or a restored snapshot. A run left open would block the next one.
func failInterruptedServiceBackups(ctx context.Context, orch *orchestrator.Orchestrator) {
	rows, err := orch.DB().QueryContext(ctx, "SELECT id, service_id, plan_id, started_at FROM service_backups WHERE status = 'running'")
	if err != nil {
		log.Printf("[tako-service-backups] could not look for interrupted backups: %v", err)
		return
	}
	type run struct{ id, service, plan, started string }
	var open []run
	for rows.Next() {
		var r run
		if err = rows.Scan(&r.id, &r.service, &r.plan, &r.started); err != nil {
			break
		}
		open = append(open, r)
	}
	if err := errors.Join(err, rows.Err(), rows.Close()); err != nil {
		log.Printf("[tako-service-backups] could not look for interrupted backups: %v", err)
	}
	for _, r := range open {
		started, _ := time.Parse(time.RFC3339, r.started)
		if err := finishServiceBackup(ctx, orch, r.id, r.service, r.plan, serviceBackupResult{StartedAt: started}, false, errors.New("the backup was interrupted")); err != nil {
			log.Printf("[tako-service-backups] could not close an interrupted backup: %v", err)
		}
	}
}

// backupDatabaseType is the dump to take. An unknown type is an error: it would leave a backup
// without the database in it.
func backupDatabaseType(cfg ServiceBackupConfig, srv db.Service, envVars []db.ServiceEnvVar) (string, error) {
	dbType := strings.ToLower(cfg.DatabaseType)
	if dbType == "" || dbType == "auto" {
		if dbType = strings.ToLower(srv.DatabaseType); dbType == "" {
			dbType = detectDatabaseType(srv.Image, envVars, cfg.TargetContainer)
		}
	}
	switch dbType {
	case "postgresql":
		return "postgres", nil
	case "valkey":
		return "redis", nil
	case "mongo":
		return "mongodb", nil
	case "postgres", "mysql", "mariadb", "redis", "mongodb", "none":
		return dbType, nil
	}
	return "", fmt.Errorf("no dump is known for the database type %q", dbType)
}

// dumpScript runs a dump inside the container and prints its size and then its content as base64.
// The agent sends output as text with stdout and stderr mixed, which damages a dump sent as it is.
func dumpScript(cmd string) string {
	return `f=$(mktemp) && e=$(mktemp) || exit 1
trap 'rm -f "$f" "$e"' EXIT
( ` + cmd + ` ) >"$f" 2>"$e"
c=$?
if [ "$c" -ne 0 ]; then tail -n 3 "$e"; exit "$c"; fi
wc -c <"$f" && base64 "$f"`
}

// readDump decodes what dumpScript printed. The size shows whether all of it arrived.
func readDump(out string) ([]byte, error) {
	size, encoded, _ := strings.Cut(strings.TrimSpace(out), "\n")
	want, err := strconv.Atoi(strings.TrimSpace(size))
	if err != nil {
		return nil, errors.New("came back unreadable")
	}
	dump, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(encoded), ""))
	if err != nil || len(dump) != want {
		return nil, fmt.Errorf("arrived incomplete, %d of %d bytes", len(dump), want)
	}
	if want == 0 {
		return nil, errors.New("is empty")
	}
	return dump, nil
}
