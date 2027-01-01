package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

const (
	volumeBackupActionPrefix       = "volume-backup:"
	volumeBackupDeleteActionPrefix = "volume-backup-delete:"
	volumeRestoreActionPrefix      = "volume-restore:"
)

// VolumeBackupConfigResponse describes a scheduled/configured per-service volume backup rule.
type VolumeBackupConfigResponse struct {
	ID                  string `json:"id"`
	ServiceID           string `json:"serviceId"`
	VolumeSource        string `json:"volumeSource"`
	VolumeTarget        string `json:"volumeTarget"`
	VolumeType          string `json:"volumeType"`
	Enabled             bool   `json:"enabled"`
	CronSchedule        string `json:"cronSchedule"`
	RetentionCount      int    `json:"retentionCount"`
	DestinationBucketID string `json:"destinationBucketId"`
	Prefix              string `json:"prefix"`
	LastBackupAt        string `json:"lastBackupAt"`
	LastBackupStatus    string `json:"lastBackupStatus"`
	CreatedAt           string `json:"createdAt"`
	UpdatedAt           string `json:"updatedAt"`
}

// VolumeBackupResponse describes a single executed volume backup artifact and verification metadata.
type VolumeBackupResponse struct {
	ID                  string `json:"id"`
	ServiceID           string `json:"serviceId"`
	ConfigID            string `json:"configId"`
	VolumeSource        string `json:"volumeSource"`
	VolumeTarget        string `json:"volumeTarget"`
	VolumeType          string `json:"volumeType"`
	Filename            string `json:"filename"`
	S3Key               string `json:"s3Key"`
	DestinationBucketID string `json:"destinationBucketId"`
	SizeBytes           int64  `json:"sizeBytes"`
	Checksum            string `json:"checksum"`
	Status              string `json:"status"`
	StorageSource       string `json:"storageSource"`
	ErrorMessage        string `json:"errorMessage,omitempty"`
	CreatedAt           string `json:"createdAt"`
	CompletedAt         string `json:"completedAt,omitempty"`
}

type volumeBackupConfigRequest struct {
	VolumeSource   string `json:"volumeSource"`
	VolumeTarget   string `json:"volumeTarget"`
	VolumeType     string `json:"volumeType"`
	Enabled        *bool  `json:"enabled"`
	CronSchedule   string `json:"cronSchedule"`
	RetentionCount *int   `json:"retentionCount"`
	// An empty bucket means storage on the node, and an empty prefix the default one. Left out of an
	// update, they keep their value.
	DestinationBucketID *string `json:"destinationBucketId"`
	Prefix              *string `json:"prefix"`
}

type triggerVolumeBackupRequest struct {
	ConfigID            string `json:"configId,omitempty"`
	VolumeSource        string `json:"volumeSource,omitempty"`
	VolumeTarget        string `json:"volumeTarget,omitempty"`
	VolumeType          string `json:"volumeType,omitempty"`
	DestinationBucketID string `json:"destinationBucketId,omitempty"`
	Prefix              string `json:"prefix,omitempty"`
}

var (
	serverSafeVolNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

	serverBlockedBindExact = map[string]bool{
		"/":                    true,
		"/var/run/docker.sock": true,
		"/run/docker.sock":     true,
	}
	serverBlockedBindPrefixes = []string{
		"/etc", "/proc", "/sys", "/dev", "/boot", "/root",
		"/bin", "/sbin", "/usr", "/lib", "/lib64",
	}
)

func validateVolumeBackupTargetAndSource(volumeType, source, target string) (string, string, string, error) {
	vType := strings.ToLower(strings.TrimSpace(volumeType))
	if vType == "" {
		vType = "volume"
	}
	if vType != "volume" && vType != "bind" {
		return "", "", "", fmt.Errorf("invalid volumeType %q: must be 'volume' or 'bind'", volumeType)
	}

	src := strings.TrimSpace(source)
	if src == "" {
		return "", "", "", fmt.Errorf("volumeSource is required")
	}
	if strings.Contains(src, "..") || strings.ContainsAny(src, ":\x00\n\r") {
		return "", "", "", fmt.Errorf("invalid volumeSource %q: path traversal or invalid characters not allowed", source)
	}

	if vType == "volume" {
		if !serverSafeVolNameRe.MatchString(src) {
			return "", "", "", fmt.Errorf("invalid volumeSource %q for named volume", source)
		}
	} else {
		if !strings.HasPrefix(src, "/") {
			return "", "", "", fmt.Errorf("bind volumeSource %q must be an absolute path", source)
		}
		cleaned := filepath.Clean(src)
		if serverBlockedBindExact[cleaned] {
			return "", "", "", fmt.Errorf("bind volumeSource %q targets a protected system path", cleaned)
		}
		for _, pfx := range serverBlockedBindPrefixes {
			if cleaned == pfx || strings.HasPrefix(cleaned, pfx+"/") {
				return "", "", "", fmt.Errorf("bind volumeSource %q targets a protected system directory", cleaned)
			}
		}
		src = cleaned
	}

	tgt := strings.TrimSpace(target)
	if tgt != "" {
		if !strings.HasPrefix(tgt, "/") || strings.Contains(tgt, "..") || strings.ContainsAny(tgt, ":\x00\n\r") {
			return "", "", "", fmt.Errorf("invalid volumeTarget %q: must be an absolute path without '..'", target)
		}
	}
	return vType, src, tgt, nil
}

func sanitizeS3Prefix(prefix string) string {
	clean := strings.Trim(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")
	if strings.Contains(clean, "..") {
		return ""
	}
	return clean
}

func registerServiceVolumeBackupRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Get("/{id}/volume-backups/configs", handleListVolumeBackupConfigs(orch))
	r.With(RequireAdmin, needsContainers(orch)).Post("/{id}/volume-backups/configs", handleCreateVolumeBackupConfig(orch))
	r.With(RequireAdmin).Put("/{id}/volume-backups/configs/{configId}", handleUpdateVolumeBackupConfig(orch))
	r.With(RequireAdmin).Delete("/{id}/volume-backups/configs/{configId}", handleDeleteVolumeBackupConfig(orch))

	r.Get("/{id}/volume-backups", handleListVolumeBackups(orch))
	r.With(RequireAdmin, needsContainers(orch)).Post("/{id}/volume-backups/trigger", handleTriggerVolumeBackup(orch))
	r.With(RequireAdmin).Post("/{id}/volume-backups/{backupId}/restore", handleRestoreVolumeBackup(orch))
	r.With(RequireAdmin).Delete("/{id}/volume-backups/{backupId}", handleDeleteVolumeBackup(orch))
}

func scanVolumeBackupConfig(scanner interface{ Scan(...any) error }) (VolumeBackupConfigResponse, error) {
	var c VolumeBackupConfigResponse
	var enabled int64
	var createdAt, updatedAt time.Time
	err := scanner.Scan(
		&c.ID, &c.ServiceID, &c.VolumeSource, &c.VolumeTarget, &c.VolumeType,
		&enabled, &c.CronSchedule, &c.RetentionCount, &c.DestinationBucketID, &c.Prefix,
		&c.LastBackupAt, &c.LastBackupStatus, &createdAt, &updatedAt,
	)
	if err != nil {
		return c, err
	}
	c.Enabled = enabled != 0
	c.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	c.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
	return c, nil
}

func scanVolumeBackupRecord(scanner interface{ Scan(...any) error }) (VolumeBackupResponse, error) {
	var b VolumeBackupResponse
	var createdAt time.Time
	err := scanner.Scan(
		&b.ID, &b.ServiceID, &b.ConfigID, &b.VolumeSource, &b.VolumeTarget, &b.VolumeType,
		&b.Filename, &b.S3Key, &b.DestinationBucketID, &b.SizeBytes, &b.Checksum,
		&b.Status, &b.StorageSource, &b.ErrorMessage, &createdAt, &b.CompletedAt,
	)
	if err != nil {
		return b, err
	}
	b.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	return b, nil
}

func handleListVolumeBackupConfigs(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		if _, err := orch.Queries().GetServiceByID(r.Context(), serviceID); err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}

		rows, err := orch.DB().QueryContext(r.Context(), `
			SELECT id, service_id, volume_source, volume_target, volume_type,
			       enabled, cron_schedule, retention_count, destination_bucket_id, prefix,
			       last_backup_at, last_backup_status, created_at, updated_at
			FROM service_volume_backup_configs
			WHERE service_id = ?
			ORDER BY created_at DESC, rowid DESC`, serviceID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		defer rows.Close()

		items := make([]VolumeBackupConfigResponse, 0)
		for rows.Next() {
			c, scanErr := scanVolumeBackupConfig(rows)
			if scanErr == nil {
				items = append(items, c)
			}
		}
		RespondJSON(w, http.StatusOK, items)
	}
}

func handleCreateVolumeBackupConfig(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		srv, err := orch.Queries().GetServiceByID(r.Context(), serviceID)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}

		var req volumeBackupConfigRequest
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		vType, src, tgt, valErr := validateVolumeBackupTargetAndSource(req.VolumeType, req.VolumeSource, req.VolumeTarget)
		if valErr != nil {
			RespondError(w, http.StatusBadRequest, valErr.Error())
			return
		}
		if tgt == "" {
			tgt = "/data"
		}

		cronExpr := strings.TrimSpace(req.CronSchedule)
		if cronExpr == "" {
			cronExpr = "0 3 * * *"
		}
		if err := orchestrator.ValidateCron(cronExpr); err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}

		retention := 7
		if req.RetentionCount != nil {
			retention = *req.RetentionCount
		}
		if retention < 1 || retention > 365 {
			RespondError(w, http.StatusBadRequest, "retentionCount must be between 1 and 365")
			return
		}

		enabledInt := int64(0)
		if req.Enabled != nil && *req.Enabled {
			enabledInt = 1
		}

		cfgID := "vbc-" + randomHexID(8)
		var prefix, bucketID string
		if req.Prefix != nil {
			prefix = sanitizeS3Prefix(*req.Prefix)
		}
		if req.DestinationBucketID != nil {
			bucketID = strings.TrimSpace(*req.DestinationBucketID)
		}

		_, err = orch.DB().ExecContext(r.Context(), `
			INSERT INTO service_volume_backup_configs (
				id, service_id, volume_source, volume_target, volume_type,
				enabled, cron_schedule, retention_count, destination_bucket_id, prefix
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			cfgID, serviceID, src, tgt, vType, enabledInt, cronExpr, retention, bucketID, prefix,
		)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		row := orch.DB().QueryRowContext(r.Context(), `
			SELECT id, service_id, volume_source, volume_target, volume_type,
			       enabled, cron_schedule, retention_count, destination_bucket_id, prefix,
			       last_backup_at, last_backup_status, created_at, updated_at
			FROM service_volume_backup_configs WHERE id = ?`, cfgID)
		created, err := scanVolumeBackupConfig(row)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "create_volume_backup_config",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata: map[string]any{
				"configId":     cfgID,
				"volumeSource": src,
				"cronSchedule": cronExpr,
			},
		})

		RespondJSON(w, http.StatusCreated, created)
	}
}

func handleUpdateVolumeBackupConfig(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		configID := chi.URLParam(r, "configId")

		existingRow := orch.DB().QueryRowContext(r.Context(), `
			SELECT id, service_id, volume_source, volume_target, volume_type,
			       enabled, cron_schedule, retention_count, destination_bucket_id, prefix,
			       last_backup_at, last_backup_status, created_at, updated_at
			FROM service_volume_backup_configs WHERE id = ? AND service_id = ?`, configID, serviceID)
		existing, err := scanVolumeBackupConfig(existingRow)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "volume backup config not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		var req volumeBackupConfigRequest
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		vType := existing.VolumeType
		if strings.TrimSpace(req.VolumeType) != "" {
			vType = req.VolumeType
		}
		src := existing.VolumeSource
		if strings.TrimSpace(req.VolumeSource) != "" {
			src = req.VolumeSource
		}
		tgt := existing.VolumeTarget
		if strings.TrimSpace(req.VolumeTarget) != "" {
			tgt = req.VolumeTarget
		}
		vType, src, tgt, valErr := validateVolumeBackupTargetAndSource(vType, src, tgt)
		if valErr != nil {
			RespondError(w, http.StatusBadRequest, valErr.Error())
			return
		}

		cronExpr := existing.CronSchedule
		if strings.TrimSpace(req.CronSchedule) != "" {
			cronExpr = strings.TrimSpace(req.CronSchedule)
			if err := orchestrator.ValidateCron(cronExpr); err != nil {
				RespondError(w, http.StatusBadRequest, err.Error())
				return
			}
		}

		retention := existing.RetentionCount
		if req.RetentionCount != nil {
			retention = *req.RetentionCount
			if retention < 1 || retention > 365 {
				RespondError(w, http.StatusBadRequest, "retentionCount must be between 1 and 365")
				return
			}
		}

		enabledInt := int64(0)
		if (req.Enabled != nil && *req.Enabled) || (req.Enabled == nil && existing.Enabled) {
			enabledInt = 1
		}

		bucketID := existing.DestinationBucketID
		if req.DestinationBucketID != nil {
			bucketID = strings.TrimSpace(*req.DestinationBucketID)
		}
		prefix := existing.Prefix
		if req.Prefix != nil {
			prefix = sanitizeS3Prefix(*req.Prefix)
		}

		_, err = orch.DB().ExecContext(r.Context(), `
			UPDATE service_volume_backup_configs
			SET volume_source = ?, volume_target = ?, volume_type = ?,
			    enabled = ?, cron_schedule = ?, retention_count = ?,
			    destination_bucket_id = ?, prefix = ?, updated_at = CURRENT_TIMESTAMP
			WHERE id = ? AND service_id = ?`,
			src, tgt, vType, enabledInt, cronExpr, retention, bucketID, prefix, configID, serviceID,
		)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		updatedRow := orch.DB().QueryRowContext(r.Context(), `
			SELECT id, service_id, volume_source, volume_target, volume_type,
			       enabled, cron_schedule, retention_count, destination_bucket_id, prefix,
			       last_backup_at, last_backup_status, created_at, updated_at
			FROM service_volume_backup_configs WHERE id = ? AND service_id = ?`, configID, serviceID)
		updated, err := scanVolumeBackupConfig(updatedRow)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		RespondJSON(w, http.StatusOK, updated)
	}
}

func handleDeleteVolumeBackupConfig(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		configID := chi.URLParam(r, "configId")

		res, err := orch.DB().ExecContext(r.Context(), "DELETE FROM service_volume_backup_configs WHERE id = ? AND service_id = ?", configID, serviceID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if rows, _ := res.RowsAffected(); rows == 0 {
			RespondError(w, http.StatusNotFound, "volume backup config not found")
			return
		}
		volumes, err := volumeBackupHealth(r.Context(), orch, time.Now())
		if err == nil {
			err = endAlertsOfDeletedPlan(r.Context(), orch, volumes, serviceID, serviceID)
		}
		if err != nil {
			log.Printf("[tako-alerts] end the backup alerts of service %s: %v", serviceID, err)
		}
		RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
	}
}

func handleListVolumeBackups(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		if _, err := orch.Queries().GetServiceByID(r.Context(), serviceID); err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}

		rows, err := orch.DB().QueryContext(r.Context(), `
			SELECT id, service_id, config_id, volume_source, volume_target, volume_type,
			       filename, s3_key, destination_bucket_id, size_bytes, checksum,
			       status, storage_source, error_message, created_at, completed_at
			FROM service_volume_backups
			WHERE service_id = ?
			ORDER BY created_at DESC, rowid DESC`, serviceID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		defer rows.Close()

		items := make([]VolumeBackupResponse, 0)
		for rows.Next() {
			b, scanErr := scanVolumeBackupRecord(rows)
			if scanErr == nil {
				items = append(items, b)
			}
		}
		RespondJSON(w, http.StatusOK, items)
	}
}

func handleTriggerVolumeBackup(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		srv, err := orch.Queries().GetServiceByID(r.Context(), serviceID)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}

		var req triggerVolumeBackupRequest
		_ = DecodeJSON(r, &req) // body is optional

		var cfg *VolumeBackupConfigResponse
		if strings.TrimSpace(req.ConfigID) != "" {
			row := orch.DB().QueryRowContext(r.Context(), `
				SELECT id, service_id, volume_source, volume_target, volume_type,
				       enabled, cron_schedule, retention_count, destination_bucket_id, prefix,
				       last_backup_at, last_backup_status, created_at, updated_at
				FROM service_volume_backup_configs WHERE id = ? AND service_id = ?`, strings.TrimSpace(req.ConfigID), serviceID)
			found, cfgErr := scanVolumeBackupConfig(row)
			if cfgErr != nil {
				if errors.Is(cfgErr, sql.ErrNoRows) {
					RespondError(w, http.StatusNotFound, "volume backup config not found")
					return
				}
				RespondError(w, http.StatusInternalServerError, cfgErr.Error())
				return
			}
			cfg = &found
		}

		vType := strings.TrimSpace(req.VolumeType)
		vSource := strings.TrimSpace(req.VolumeSource)
		vTarget := strings.TrimSpace(req.VolumeTarget)
		bucketID := strings.TrimSpace(req.DestinationBucketID)
		prefix := sanitizeS3Prefix(req.Prefix)
		retentionCount := 0
		configID := ""

		if cfg != nil {
			configID = cfg.ID
			retentionCount = cfg.RetentionCount
			if vType == "" {
				vType = cfg.VolumeType
			}
			if vSource == "" {
				vSource = cfg.VolumeSource
			}
			if vTarget == "" {
				vTarget = cfg.VolumeTarget
			}
			if bucketID == "" {
				bucketID = cfg.DestinationBucketID
			}
			if prefix == "" {
				prefix = cfg.Prefix
			}
		}

		// Fall back to the service's first configured volume if still unspecified
		if vSource == "" && srv.Volumes != "" {
			var vols []orchestrator.ServiceVolume
			if err := json.Unmarshal([]byte(srv.Volumes), &vols); err == nil && len(vols) > 0 {
				vType = vols[0].Type
				vSource = vols[0].Source
				vTarget = vols[0].Target
			}
		}

		vType, vSource, vTarget, valErr := validateVolumeBackupTargetAndSource(vType, vSource, vTarget)
		if valErr != nil {
			RespondError(w, http.StatusBadRequest, valErr.Error())
			return
		}

		// The backup outlives the request: a large volume takes longer than a browser waits.
		type outcome struct {
			backup VolumeBackupResponse
			err    error
		}
		done := make(chan outcome, 1)
		started := make(chan string, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), volumeBackupTimeout)
			defer cancel()
			b, err := executeServiceVolumeBackup(ctx, orch, srv, configID, vType, vSource, vTarget, bucketID, prefix, retentionCount, started)
			done <- outcome{b, err}
		}()
		var backup VolumeBackupResponse
		var execErr error
		select {
		case o := <-done:
			backup, execErr = o.backup, o.err
		case <-time.After(volumeBackupWait):
			select {
			case id := <-started:
				running, err := loadVolumeBackupByID(r.Context(), orch, id, serviceID)
				if err != nil {
					RespondError(w, http.StatusInternalServerError, err.Error())
					return
				}
				RespondJSON(w, http.StatusAccepted, running)
			case o := <-done:
				RespondError(w, http.StatusInternalServerError, fmt.Sprintf("the backup could not start: %v", o.err))
			}
			return
		}
		if errors.Is(execErr, errVolumeBackupRunning) {
			RespondError(w, http.StatusConflict, execErr.Error())
			return
		}
		if execErr != nil {
			RespondJSON(w, http.StatusBadGateway, map[string]any{
				"error":  execErr.Error(),
				"backup": backup,
			})
			return
		}
		RespondJSON(w, http.StatusCreated, backup)
	}
}

const volumeBackupTimeout = 6 * time.Hour

// volumeBackupWait is how long a request waits for the backup it started before it answers 202.
var volumeBackupWait = 25 * time.Second

var errVolumeBackupRunning = errors.New("a backup of this volume is already running")

// executeServiceVolumeBackup runs a backup to its end. It sends the ID of the record on started, if
// given, once the backup is running.
func executeServiceVolumeBackup(
	ctx context.Context,
	orch *orchestrator.Orchestrator,
	srv db.Service,
	configID, volumeType, volumeSource, volumeTarget, destBucketID, prefix string,
	retentionCount int,
	started chan<- string,
) (VolumeBackupResponse, error) {
	backupID := "vb-" + randomHexID(8)
	now := time.Now().UTC()
	filename := fmt.Sprintf("vol-%s-%s-%s.tar.gz", srv.Slug, now.Format("20060102-150405"), randomHexID(3))

	var s3Key, presignedPutURL string
	storageSource := "local"
	usedBucketID := destBucketID
	var bucket *S3BucketConfig
	var bucketErr error
	if destBucketID != "" {
		if bucket = selectTargetS3Bucket(ctx, orch, destBucketID); bucket == nil {
			bucketErr = errS3BucketGone
		}
	}
	if bucket != nil {
		usedBucketID = bucket.ID
		if prefix != "" {
			s3Key = fmt.Sprintf("%s/%s/%s", prefix, srv.Slug, filename)
		} else {
			s3Key = fmt.Sprintf("volumes/%s/%s", srv.Slug, filename)
		}
		if u, err := generateS3PresignedURL(bucket, http.MethodPut, s3Key, volumeBackupTimeout); err == nil {
			presignedPutURL = u
			storageSource = "s3"
		}
	}

	res, err := orch.DB().ExecContext(ctx, `
		INSERT INTO service_volume_backups (
			id, service_id, config_id, volume_source, volume_target, volume_type,
			filename, s3_key, destination_bucket_id, status, storage_source
		) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, 'running', ?
		WHERE NOT EXISTS (
			SELECT 1 FROM service_volume_backups WHERE service_id = ? AND volume_source = ? AND status = 'running'
		)`,
		backupID, srv.ID, configID, volumeSource, volumeTarget, volumeType,
		filename, s3Key, usedBucketID, storageSource, srv.ID, volumeSource,
	)
	if err != nil {
		return VolumeBackupResponse{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return VolumeBackupResponse{}, errors.Join(errVolumeBackupRunning, err)
	}
	if started != nil {
		started <- backupID
	}

	payloadBytes, _ := json.Marshal(map[string]any{
		"backupId":        backupID,
		"volumeType":      volumeType,
		"volumeSource":    volumeSource,
		"volumeTarget":    volumeTarget,
		"filename":        filename,
		"presignedPutUrl": presignedPutURL,
		"localDir":        strings.TrimSpace(os.Getenv("TAKO_VOLUME_BACKUP_DIR")),
	})

	msg, dispatchErr := "", bucketErr
	if bucketErr == nil {
		msg, dispatchErr = orch.DispatchContainerActionWithResult(ctx, srv.NodeID, "tako-app-"+srv.Slug, volumeBackupActionPrefix+string(payloadBytes), volumeBackupTimeout)
	}
	// Whatever ended the wait, the outcome has to be recorded.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	completedAt := time.Now().UTC().Format(time.RFC3339)

	if dispatchErr != nil {
		_, _ = orch.DB().ExecContext(ctx, `
			UPDATE service_volume_backups
			SET status = 'failed', error_message = ?, completed_at = ?
			WHERE id = ?`, dispatchErr.Error(), completedAt, backupID)
		if configID != "" {
			_, _ = orch.DB().ExecContext(ctx, `
				UPDATE service_volume_backup_configs
				SET last_backup_at = ?, last_backup_status = 'failed', updated_at = CURRENT_TIMESTAMP
				WHERE id = ?`, completedAt, configID)
		}
		rec, _ := loadVolumeBackupByID(ctx, orch, backupID, srv.ID)
		return rec, dispatchErr
	}

	var agentRes struct {
		SizeBytes     int64  `json:"sizeBytes"`
		Checksum      string `json:"checksum"`
		StorageSource string `json:"storageSource"`
	}
	_ = json.Unmarshal([]byte(msg), &agentRes)
	if agentRes.StorageSource != "" {
		storageSource = agentRes.StorageSource
	}

	_, _ = orch.DB().ExecContext(ctx, `
		UPDATE service_volume_backups
		SET size_bytes = ?, checksum = ?, status = 'completed', storage_source = ?, completed_at = ?
		WHERE id = ?`, agentRes.SizeBytes, agentRes.Checksum, storageSource, completedAt, backupID)

	if configID != "" {
		_, _ = orch.DB().ExecContext(ctx, `
			UPDATE service_volume_backup_configs
			SET last_backup_at = ?, last_backup_status = 'completed', updated_at = CURRENT_TIMESTAMP
			WHERE id = ?`, completedAt, configID)
		if retentionCount > 0 {
			pruneVolumeBackups(ctx, orch, srv.ID, configID, retentionCount)
		}
	}

	_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
		Action:     "trigger_volume_backup",
		TargetType: "service",
		TargetID:   srv.ID,
		TargetName: srv.Name,
		Metadata: map[string]any{
			"backupId":      backupID,
			"volumeSource":  volumeSource,
			"sizeBytes":     agentRes.SizeBytes,
			"storageSource": storageSource,
		},
	})

	rec, err := loadVolumeBackupByID(ctx, orch, backupID, srv.ID)
	return rec, err
}

func loadVolumeBackupByID(ctx context.Context, orch *orchestrator.Orchestrator, backupID, serviceID string) (VolumeBackupResponse, error) {
	row := orch.DB().QueryRowContext(ctx, `
		SELECT id, service_id, config_id, volume_source, volume_target, volume_type,
		       filename, s3_key, destination_bucket_id, size_bytes, checksum,
		       status, storage_source, error_message, created_at, completed_at
		FROM service_volume_backups
		WHERE id = ? AND service_id = ?`, backupID, serviceID)
	return scanVolumeBackupRecord(row)
}

func pruneVolumeBackups(ctx context.Context, orch *orchestrator.Orchestrator, serviceID, configID string, keep int) {
	if keep <= 0 {
		return
	}
	rows, err := orch.DB().QueryContext(ctx, `
		SELECT id, service_id, config_id, volume_source, volume_target, volume_type,
		       filename, s3_key, destination_bucket_id, size_bytes, checksum,
		       status, storage_source, error_message, created_at, completed_at
		FROM service_volume_backups
		WHERE service_id = ? AND config_id = ? AND status = 'completed'
		ORDER BY created_at DESC, rowid DESC`, serviceID, configID)
	if err != nil {
		return
	}
	var all []VolumeBackupResponse
	for rows.Next() {
		if b, scanErr := scanVolumeBackupRecord(rows); scanErr == nil {
			all = append(all, b)
		}
	}
	_ = rows.Close()

	if len(all) <= keep {
		return
	}
	for _, old := range all[keep:] {
		if err := deleteVolumeBackupArtifact(ctx, orch, old); err != nil {
			log.Printf("[tako-volume-backups] retention: %s: %v", old.Filename, err)
			continue
		}
		_, _ = orch.DB().ExecContext(ctx, "DELETE FROM service_volume_backups WHERE id = ?", old.ID)
	}
}

// deleteVolumeBackupArtifact deletes the file of a backup from the bucket or from the node. A file
// that is already gone is no error.
func deleteVolumeBackupArtifact(ctx context.Context, orch *orchestrator.Orchestrator, b VolumeBackupResponse) error {
	if b.StorageSource == "s3" && b.S3Key != "" {
		return deleteS3Object(ctx, selectTargetS3Bucket(ctx, orch, b.DestinationBucketID), b.S3Key)
	}
	srv, err := orch.Queries().GetServiceByID(ctx, b.ServiceID)
	if err != nil {
		return fmt.Errorf("find the node of the backup: %w", err)
	}
	if orch.GetAgentSession(srv.NodeID) == nil {
		return errors.New("the node is offline")
	}
	payload, err := json.Marshal(map[string]string{
		"filename": b.Filename,
		"localDir": strings.TrimSpace(os.Getenv("TAKO_VOLUME_BACKUP_DIR")),
	})
	if err != nil {
		return err
	}
	_, err = orch.DispatchContainerActionWithResult(ctx, srv.NodeID, "tako-app-"+srv.Slug, volumeBackupDeleteActionPrefix+string(payload), 0)
	if err != nil && strings.HasPrefix(err.Error(), "unsupported action") {
		return errors.New("the agent on this node is too old to delete backups. Update the agent first")
	}
	return err
}

// volumeRestoreStopWait leaves room for a container that takes its time to stop.
const volumeRestoreStopWait = 2 * time.Minute

func handleRestoreVolumeBackup(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		backupID := chi.URLParam(r, "backupId")

		// A deploy or a move that starts from here on waits for the end of the restore, a manual start is refused.
		release, held := orch.HoldService(serviceID)
		if !held {
			RespondError(w, http.StatusConflict, "a deployment, a start or stop, or another restore of this service is running, wait for it to end")
			return
		}
		defer release()

		srv, err := orch.Queries().GetServiceByID(r.Context(), serviceID)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}

		backup, err := loadVolumeBackupByID(r.Context(), orch, backupID, serviceID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "volume backup not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if backup.Status != "completed" {
			RespondError(w, http.StatusBadRequest, "only completed volume backups can be restored")
			return
		}

		var presignedGetURL, localPath string
		if backup.StorageSource == "s3" && backup.S3Key != "" {
			bucket := selectTargetS3Bucket(r.Context(), orch, backup.DestinationBucketID)
			if bucket == nil {
				RespondError(w, http.StatusBadRequest, "configured S3 bucket for this backup is no longer available")
				return
			}
			u, err := generateS3PresignedURL(bucket, http.MethodGet, backup.S3Key, volumeBackupTimeout)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, "failed to presign S3 download URL: "+err.Error())
				return
			}
			presignedGetURL = u
		} else if overrideDir := strings.TrimSpace(os.Getenv("TAKO_VOLUME_BACKUP_DIR")); overrideDir != "" {
			localPath = filepath.Join(overrideDir, filepath.Base(backup.Filename))
		}

		containerTarget := "tako-app-" + srv.Slug

		// 1. Stop running service container before writing to its volume
		// From here on the restore runs to its end: a closed browser must not start the container
		// while its volume is being written.
		ctx := context.WithoutCancel(r.Context())
		_, stopErr := orch.DispatchContainerActionWithResult(ctx, srv.NodeID, containerTarget, "stop", volumeRestoreStopWait)
		noContainer := stopErr != nil && strings.Contains(stopErr.Error(), "No such container")
		wasRunning := srv.Status != "stopped" && !noContainer
		start := func() error {
			if !wasRunning {
				return nil
			}
			return orch.DispatchContainerAction(ctx, srv.NodeID, containerTarget, "start")
		}
		if stopErr != nil && !noContainer {
			message := "the service did not stop, so its volume was not touched: " + stopErr.Error()
			if err := start(); err != nil { // the stop may still have happened
				message += "; it could not be started again: " + err.Error()
			}
			_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
				Action: "restore_volume_backup", TargetType: "service", TargetID: srv.ID, TargetName: srv.Name,
				Metadata: map[string]any{"backupId": backup.ID, "volumeSource": backup.VolumeSource, "restored": false, "error": message},
			})
			RespondError(w, http.StatusBadGateway, message)
			return
		}

		// 2. Dispatch volume-restore with SHA-256 verification
		restorePayload, _ := json.Marshal(map[string]any{
			"backupId":         backup.ID,
			"volumeType":       backup.VolumeType,
			"volumeSource":     backup.VolumeSource,
			"volumeTarget":     backup.VolumeTarget,
			"filename":         backup.Filename,
			"presignedGetUrl":  presignedGetURL,
			"localPath":        localPath,
			"expectedChecksum": backup.Checksum,
		})
		_, restoreErr := orch.DispatchContainerActionWithResult(ctx, srv.NodeID, containerTarget, volumeRestoreActionPrefix+string(restorePayload), volumeBackupTimeout)

		// 3. A service that ran before starts again, also when the restore returned an error
		startErr := start()

		auditMeta := map[string]any{
			"backupId":     backup.ID,
			"volumeSource": backup.VolumeSource,
			"checksum":     backup.Checksum,
			"restored":     restoreErr == nil,
		}
		if restoreErr != nil {
			auditMeta["error"] = restoreErr.Error()
		}
		if startErr != nil {
			auditMeta["startError"] = startErr.Error()
		}
		_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
			Action:     "restore_volume_backup",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata:   auditMeta,
		})

		if restoreErr != nil {
			message := "volume restore failed: " + restoreErr.Error()
			if startErr != nil {
				message += "; the service could not be started again: " + startErr.Error()
			}
			RespondError(w, http.StatusBadGateway, message)
			return
		}
		if startErr != nil {
			RespondError(w, http.StatusBadGateway, "the volume was restored, but the service could not be started again: "+startErr.Error())
			return
		}

		RespondJSON(w, http.StatusOK, map[string]any{
			"restored": true,
			"backupId": backup.ID,
			"checksum": backup.Checksum,
		})
	}
}

func handleDeleteVolumeBackup(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		backupID := chi.URLParam(r, "backupId")

		backup, err := loadVolumeBackupByID(r.Context(), orch, backupID, serviceID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "volume backup not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		if backup.Status == "running" {
			RespondError(w, http.StatusConflict, "the backup is still running, wait for it to end")
			return
		}
		if err := deleteVolumeBackupArtifact(r.Context(), orch, backup); err != nil {
			RespondError(w, http.StatusBadGateway, "the file could not be deleted, so the backup stays in the list: "+err.Error())
			return
		}
		if _, err := orch.DB().ExecContext(r.Context(), "DELETE FROM service_volume_backups WHERE id = ? AND service_id = ?", backupID, serviceID); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "delete_volume_backup",
			TargetType: "service",
			TargetID:   serviceID,
			TargetName: backup.Filename,
			Metadata: map[string]any{
				"backupId": backupID,
			},
		})

		RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
	}
}

// matchesVolumeBackupCron checks whether a 5-field cron expression or @ alias matches nowUTC.
func matchesVolumeBackupCron(expr string, nowUTC time.Time) bool {
	sched := strings.TrimSpace(expr)
	switch sched {
	case "@hourly":
		sched = "0 * * * *"
	case "@daily", "@midnight":
		sched = "0 0 * * *"
	case "@weekly":
		sched = "0 0 * * 0"
	case "@monthly":
		sched = "0 0 1 * *"
	}
	parts := strings.Fields(sched)
	if len(parts) != 5 {
		return false
	}
	return orchestrator.MatchCronPart(parts[0], nowUTC.Minute()) &&
		orchestrator.MatchCronPart(parts[1], nowUTC.Hour()) &&
		orchestrator.MatchCronPart(parts[2], nowUTC.Day()) &&
		orchestrator.MatchCronPart(parts[3], int(nowUTC.Month())) &&
		orchestrator.MatchCronPart(parts[4], int(nowUTC.Weekday()))
}

// StartVolumeBackupScheduler periodically checks enabled per-service volume backup schedules.
func StartVolumeBackupScheduler(ctx context.Context, orch *orchestrator.Orchestrator, checkInterval time.Duration) {
	if checkInterval <= 0 {
		checkInterval = 1 * time.Minute
	}
	failInterruptedVolumeBackups(ctx, orch)
	missed := missedVolumeBackups(ctx, orch, time.Now().UTC())
	go func() {
		ticker := time.NewTicker(checkInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				checkAndRunScheduledVolumeBackups(ctx, orch, now.UTC(), missed)
			}
		}
	}()
}

// failInterruptedVolumeBackups ends the records of backups nothing is waiting for any more, after a
// restart of this server or a restored snapshot. A record left running would block the next backup.
func failInterruptedVolumeBackups(ctx context.Context, orch *orchestrator.Orchestrator) {
	if _, err := orch.DB().ExecContext(ctx, `
		UPDATE service_volume_backups
		SET status = 'failed', error_message = 'The backup was interrupted.', completed_at = ?
		WHERE status = 'running'`, time.Now().UTC().Format(time.RFC3339)); err != nil {
		log.Printf("[tako-volume-backups] could not close interrupted backups: %v", err)
	}
}

// missedVolumeBackups returns the plans that were due while this server was off.
func missedVolumeBackups(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) map[string]bool {
	missed := map[string]bool{}
	configs, err := enabledVolumeBackupConfigs(ctx, orch)
	if err != nil {
		log.Printf("[tako-volume-backups] could not look for missed backups: %v", err)
	}
	for _, cfg := range configs {
		// A plan changed since then starts with its next regular run.
		since, _ := time.Parse(time.RFC3339, cfg.UpdatedAt)
		if last, err := time.Parse(time.RFC3339, cfg.LastBackupAt); err == nil && last.After(since) {
			since = last
		}
		oldest := now.AddDate(0, 0, -35)
		for at := now.Truncate(time.Minute); at.After(since) && at.After(oldest); at = at.Add(-time.Minute) {
			if matchesVolumeBackupCron(cfg.CronSchedule, at) {
				missed[cfg.ID] = true
				break
			}
		}
	}
	return missed
}

func enabledVolumeBackupConfigs(ctx context.Context, orch *orchestrator.Orchestrator) ([]VolumeBackupConfigResponse, error) {
	rows, err := orch.DB().QueryContext(ctx, `
		SELECT id, service_id, volume_source, volume_target, volume_type,
		       enabled, cron_schedule, retention_count, destination_bucket_id, prefix,
		       last_backup_at, last_backup_status, created_at, updated_at
		FROM service_volume_backup_configs
		WHERE enabled = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var configs []VolumeBackupConfigResponse
	for rows.Next() {
		if c, scanErr := scanVolumeBackupConfig(rows); scanErr == nil {
			configs = append(configs, c)
		}
	}
	return configs, rows.Err()
}

// checkAndRunScheduledVolumeBackups starts the plans due at nowUTC and those in missed. A plan whose
// node is offline goes into missed and runs once the node is connected.
func checkAndRunScheduledVolumeBackups(ctx context.Context, orch *orchestrator.Orchestrator, nowUTC time.Time, missed map[string]bool) {
	configs, err := enabledVolumeBackupConfigs(ctx, orch)
	if err != nil {
		log.Printf("[tako-volume-backups] could not read the backup plans: %v", err)
		return
	}
	minuteBucket := nowUTC.Format("2006-01-02T15:04")
	for _, cfg := range configs {
		due := matchesVolumeBackupCron(cfg.CronSchedule, nowUTC)
		if !due && !missed[cfg.ID] {
			continue
		}
		if cfg.LastBackupAt != "" {
			if lastT, err := time.Parse(time.RFC3339, cfg.LastBackupAt); err == nil {
				if lastT.UTC().Format("2006-01-02T15:04") == minuteBucket {
					continue
				}
			}
		}
		srv, err := orch.Queries().GetServiceByID(ctx, cfg.ServiceID)
		if err != nil {
			continue
		}
		if orch.GetAgentSession(srv.NodeID) == nil {
			missed[cfg.ID] = true
			continue
		}
		delete(missed, cfg.ID)
		go func(c VolumeBackupConfigResponse, s db.Service) {
			runCtx, cancel := context.WithTimeout(context.Background(), volumeBackupTimeout)
			defer cancel()
			if _, err := executeServiceVolumeBackup(runCtx, orch, s, c.ID, c.VolumeType, c.VolumeSource, c.VolumeTarget, c.DestinationBucketID, c.Prefix, c.RetentionCount, nil); err != nil {
				log.Printf("[tako-volume-backups] scheduled backup failed for service %s (%s): %v", s.Name, c.VolumeSource, err)
			}
		}(cfg, srv)
	}
}
