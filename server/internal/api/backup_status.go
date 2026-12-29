package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// Backup states, worst first.
const (
	backupFailed     = "failed"      // the latest attempt failed
	backupNever      = "never"       // scheduled, but nothing has succeeded yet
	backupStale      = "stale"       // the last success is too old
	backupCopyFailed = "copy_failed" // taken, but the S3 upload failed
	backupOK         = "ok"
	backupNone       = "none" // no schedule and no backup
)

var backupStateOrder = []string{backupFailed, backupNever, backupStale, backupCopyFailed, backupOK, backupNone}

const lastSnapshotFailureKey = "backup_last_failure"

// BackupHealth is how recent the backup of one thing is, read from the backups themselves.
type BackupHealth struct {
	State         string    `json:"state"`
	Scheduled     bool      `json:"scheduled"`
	LastSuccessAt string    `json:"lastSuccessAt,omitempty"`
	Locations     []string  `json:"locations,omitempty"`
	FailedAt      string    `json:"failedAt,omitempty"`
	overdue       bool      // a scheduled backup did not happen, whatever State says
	failing       bool      // the last attempt failed, also when there is no schedule any more
	stoppedAt     time.Time // when a schedule with a failed or late backup was turned off
	Error         string    `json:"error,omitempty"`
}

type ServiceBackupHealth struct {
	ServiceID   string `json:"serviceId"`
	ServiceName string `json:"serviceName"`
	ProjectID   string `json:"projectId"`
	BackupHealth
}

func handleBackupStatus(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		volumes, err := volumeBackupHealth(r.Context(), orch, now)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the volume backups")
			return
		}
		databases, err := databaseBackupHealth(r.Context(), orch, now)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the database backups")
			return
		}
		services := volumes
		for _, d := range databases {
			if i := slices.IndexFunc(volumes, func(v ServiceBackupHealth) bool { return v.ServiceID == d.ServiceID }); i >= 0 {
				services[i].BackupHealth = worseBackup(services[i].BackupHealth, d.BackupHealth)
			} else {
				services = append(services, d)
			}
		}
		RespondJSON(w, http.StatusOK, map[string]any{
			"snapshot": snapshotHealth(r.Context(), orch, now),
			"services": services,
		})
	}
}

type snapshotFailure struct {
	At    string `json:"at"`
	Error string `json:"error"`
}

func recordSnapshotFailure(ctx context.Context, orch *orchestrator.Orchestrator, cause error) {
	b, _ := json.Marshal(snapshotFailure{At: time.Now().UTC().Format(time.RFC3339), Error: cause.Error()})
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: lastSnapshotFailureKey, Value: string(b)})
}

// snapshotHealth reads the catalog and this server's disk. It does not ask S3, so it is cheap
// enough for every dashboard load.
func snapshotHealth(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) BackupHealth {
	var sched BackupScheduleConfig
	if row, err := orch.Queries().GetSetting(ctx, "backup_schedule"); err == nil {
		_ = json.Unmarshal([]byte(row.Value), &sched)
	}
	freq := strings.ToLower(strings.TrimSpace(sched.Frequency))
	h := BackupHealth{Scheduled: (sched.Enabled == nil || *sched.Enabled) && slices.Contains([]string{"hourly", "daily", "weekly"}, freq)}

	var last time.Time
	copyError := ""
	for _, s := range listStoredSnapshots(ctx, orch) {
		var locations []string
		if hasLocalCopy(s) {
			locations = append(locations, "local")
		}
		if s.S3BucketID != "" {
			locations = append(locations, "s3")
		}
		if at := snapshotTime(s); len(locations) > 0 && at.After(last) {
			last, h.LastSuccessAt, h.Locations, copyError = at, s.CreatedAt, locations, s.S3Error
		}
	}

	var failure snapshotFailure
	if row, err := orch.Queries().GetSetting(ctx, lastSnapshotFailureKey); err == nil {
		_ = json.Unmarshal([]byte(row.Value), &failure)
	}
	failedAt, _ := time.Parse(time.RFC3339, failure.At)

	maxAge := 48 * time.Hour
	if h.Scheduled && freq == "weekly" {
		maxAge = 8 * 24 * time.Hour
	}
	h.failing = failedAt.After(last) || copyError != ""
	h.overdue = h.Scheduled && !last.IsZero() && now.Sub(last) > maxAge
	switch {
	case h.Scheduled && failedAt.After(last):
		h.State, h.FailedAt, h.Error = backupFailed, failure.At, failure.Error
	case last.IsZero() && h.Scheduled:
		h.State = backupNever
	case last.IsZero():
		h.State = backupNone
	case now.Sub(last) > maxAge:
		h.State = backupStale
	case copyError != "":
		h.State, h.Error = backupCopyFailed, copyError
	default:
		h.State = backupOK
	}
	return h
}

func hasLocalCopy(s ClusterBackupSnapshot) bool {
	if !isSafeClusterSnapshotFilename(s.Filename) {
		return false
	}
	_, err := os.Stat(filepath.Join(getBackupDir(), s.Filename))
	return err == nil
}

// volumeBackupHealth reports each service that has a volume backup or an enabled plan for one. A
// service with several volumes is as healthy as its worst one, and as fresh as its oldest.
func volumeBackupHealth(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) ([]ServiceBackupHealth, error) {
	rows, err := orch.DB().QueryContext(ctx, `
		WITH volumes AS (
			SELECT service_id, volume_source FROM service_volume_backup_configs WHERE enabled = 1
			UNION
			SELECT service_id, volume_source FROM service_volume_backups WHERE status = 'completed'
		)
		SELECT s.id, s.name, s.project_id,
		       COALESCE(c.cron_schedule, ''), COALESCE(c.last_backup_status, ''),
		       COALESCE(strftime('%Y-%m-%dT%H:%M:%SZ', c.created_at), ''),
		       COALESCE(ok.completed_at, ''), COALESCE(ok.storage_source, ''),
		       COALESCE(bad.completed_at, ''),
		       COALESCE(off.cron_schedule, ''), COALESCE(strftime('%Y-%m-%dT%H:%M:%SZ', off.updated_at), '')
		FROM volumes v
		JOIN services s ON s.id = v.service_id
		LEFT JOIN service_volume_backup_configs c ON c.id = (
			SELECT id FROM service_volume_backup_configs
			WHERE service_id = v.service_id AND volume_source = v.volume_source AND enabled = 1
			ORDER BY created_at DESC LIMIT 1)
		LEFT JOIN service_volume_backup_configs off ON c.id IS NULL AND off.id = (
			SELECT id FROM service_volume_backup_configs
			WHERE service_id = v.service_id AND volume_source = v.volume_source
			ORDER BY updated_at DESC LIMIT 1)
		LEFT JOIN service_volume_backups ok ON ok.id = (
			SELECT id FROM service_volume_backups
			WHERE service_id = v.service_id AND volume_source = v.volume_source AND status = 'completed'
			ORDER BY completed_at DESC LIMIT 1)
		LEFT JOIN service_volume_backups bad ON bad.id = (
			SELECT id FROM service_volume_backups
			WHERE service_id = v.service_id AND volume_source = v.volume_source AND status = 'failed'
			ORDER BY completed_at DESC LIMIT 1)
		ORDER BY s.name, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ServiceBackupHealth{}
	for rows.Next() {
		var v ServiceBackupHealth
		var cron, status, planned, location, offCron, offAt string
		if err := rows.Scan(&v.ServiceID, &v.ServiceName, &v.ProjectID, &cron, &status, &planned,
			&v.LastSuccessAt, &location, &v.FailedAt, &offCron, &offAt); err != nil {
			return nil, err
		}
		v.Scheduled = cron != ""
		if location != "" {
			v.Locations = []string{location}
		}
		since := v.LastSuccessAt
		if since == "" {
			since = planned
		}
		v.overdue = v.Scheduled && missedVolumeBackup(cron, since, now)
		v.failing = v.FailedAt != "" && v.FailedAt >= v.LastSuccessAt
		if offCron != "" && (v.failing || missedVolumeBackup(offCron, since, now)) {
			v.stoppedAt, _ = time.Parse(time.RFC3339, offAt)
		}
		switch {
		case v.Scheduled && status == "failed" && v.FailedAt >= v.LastSuccessAt:
			v.State = backupFailed
		case v.LastSuccessAt == "":
			v.State = backupNever
		case v.overdue:
			v.State = backupStale
		default:
			v.State = backupOK
		}
		if v.State != backupFailed {
			v.FailedAt = ""
		}
		if n := len(out); n > 0 && out[n-1].ServiceID == v.ServiceID {
			out[n-1].BackupHealth = worseBackup(out[n-1].BackupHealth, v.BackupHealth)
			continue
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func worseBackup(a, b BackupHealth) BackupHealth {
	if slices.Index(backupStateOrder, b.State) < slices.Index(backupStateOrder, a.State) {
		a, b = b, a
	}
	if a.LastSuccessAt != "" && b.LastSuccessAt != "" {
		a.LastSuccessAt = min(a.LastSuccessAt, b.LastSuccessAt)
	}
	for _, l := range b.Locations {
		if !slices.Contains(a.Locations, l) {
			a.Locations = append(a.Locations, l)
		}
	}
	slices.Sort(a.Locations)
	a.Scheduled = a.Scheduled || b.Scheduled
	a.overdue = a.overdue || b.overdue
	a.failing = a.failing || b.failing
	if b.stoppedAt.After(a.stoppedAt) {
		a.stoppedAt = b.stoppedAt
	}
	return a
}

// missedVolumeBackup says whether the plan was due after since and has had an hour to finish.
func missedVolumeBackup(cron, since string, now time.Time) bool {
	last, err := time.Parse(time.RFC3339, since)
	if err != nil {
		return false
	}
	if oldest := now.AddDate(0, 0, -32); last.Before(oldest) {
		last = oldest // every plan runs at least monthly
	}
	// A backup finishes a little after the minute it was due, so the due time before it is not missed.
	return cronMatchedBetween(cron, last, now.Add(-time.Hour-time.Nanosecond))
}

// cronMatchedBetween says whether a minute after since, up to and including until, matches.
func cronMatchedBetween(cron string, since, until time.Time) bool {
	if oldest := until.AddDate(0, 0, -35); since.Before(oldest) {
		since = oldest
	}
	for t := since.UTC().Truncate(time.Minute).Add(time.Minute); !t.After(until); t = t.Add(time.Minute) {
		if matchesVolumeBackupCron(cron, t) {
			return true
		}
	}
	return false
}

// databaseBackupHealth reports each service that has a database backup plan, as healthy as its worst one.
func databaseBackupHealth(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) ([]ServiceBackupHealth, error) {
	services, err := servicesWithBackupPlans(ctx, orch)
	if err != nil {
		return nil, err
	}
	out := []ServiceBackupHealth{}
	for _, srv := range services {
		plans, err := loadServiceBackupConfigs(ctx, orch, srv.ID)
		if errors.Is(err, errUnreadablePlans) {
			out = append(out, ServiceBackupHealth{srv.ID, srv.Name, srv.ProjectID, BackupHealth{
				State: backupFailed, Scheduled: true, failing: true, Error: err.Error()}})
			continue
		} else if err != nil {
			return nil, err
		}
		var health *BackupHealth
		for _, p := range plans {
			h, err := databasePlanHealth(ctx, orch, srv.ID, p, now)
			if err != nil {
				return nil, err
			}
			if !p.Enabled && h.LastSuccessAt == "" {
				continue
			}
			if health != nil {
				h = worseBackup(*health, h)
			}
			health = &h
		}
		if health != nil {
			out = append(out, ServiceBackupHealth{srv.ID, srv.Name, srv.ProjectID, *health})
		}
	}
	return out, nil
}

func databasePlanHealth(ctx context.Context, orch *orchestrator.Orchestrator, serviceID string, p ServiceBackupConfig, now time.Time) (BackupHealth, error) {
	h := BackupHealth{Scheduled: p.Enabled}
	last := func(statuses string) (status, at, bucket, message string, err error) {
		err = orch.DB().QueryRowContext(ctx, `
			SELECT status, completed_at, s3_bucket_id, error_message FROM service_backups
			WHERE service_id = ? AND plan_id = ? AND status IN (`+statuses+`) ORDER BY rowid DESC LIMIT 1`, serviceID, p.ID).
			Scan(&status, &at, &bucket, &message)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return
	}
	latest, latestAt, _, latestError, err := last("'completed', 'failed'")
	if err != nil {
		return h, err
	}
	_, okAt, bucket, copyError, err := last("'completed'")
	if err != nil {
		return h, err
	}
	if latest == "" { // the plan may have run before runs were recorded
		if latest, latestAt = p.LastBackupStatus, p.LastBackupAt; latest != "failed" {
			okAt = latestAt
		}
	}
	h.LastSuccessAt = okAt
	if okAt != "" {
		h.Locations = []string{"local"}
		if bucket != "" {
			h.Locations = append(h.Locations, "s3")
		}
	}
	// A schedule that was just set has nothing to catch up on.
	missed := p.UpdatedAt != "" && missedVolumeBackup(p.CronSchedule, max(okAt, p.UpdatedAt), now)
	h.overdue = p.Enabled && missed
	h.failing = latest == "failed" || copyError != ""
	if !p.Enabled && (h.failing || missed) {
		h.stoppedAt, _ = time.Parse(time.RFC3339, p.UpdatedAt)
	}
	switch {
	case p.Enabled && latest == "failed":
		h.State, h.FailedAt, h.Error = backupFailed, latestAt, latestError
	case okAt == "":
		h.State = backupNever
	case h.overdue:
		h.State = backupStale
	case copyError != "":
		h.State, h.Error = backupCopyFailed, copyError
	default:
		h.State = backupOK
	}
	return h, nil
}
