package api

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// ServiceBackupConfig describes the backup schedule, database target, retention, and target S3 bucket for a service container.
type ServiceBackupConfig struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Enabled             bool   `json:"enabled"`
	CronSchedule        string `json:"cronSchedule"` // e.g. "0 2 * * *"
	TargetContainer     string `json:"targetContainer"`
	DatabaseType        string `json:"databaseType"` // "postgres", "mysql", "mariadb", "redis", "mongodb", "auto", "none"
	DatabaseName        string `json:"databaseName,omitempty"`
	DatabaseUser        string `json:"databaseUser,omitempty"`
	RetentionDays       int    `json:"retentionDays"`
	DestinationBucketID string `json:"destinationBucketId"`
	Prefix              string `json:"prefix"`
	LastBackupAt        string `json:"lastBackupAt,omitempty"`
	LastBackupStatus    string `json:"lastBackupStatus,omitempty"`
	// UpdatedAt is when the schedule was set or turned on or off. It counts from there.
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// defaultServiceBackupConfig is what a manual run uses when the service has no plan. It is never
// stored or shown as one.
func defaultServiceBackupConfig(srv db.Service) ServiceBackupConfig {
	slug := srv.Slug
	if slug == "" {
		slug = srv.ID
	}
	dbType := srv.DatabaseType
	if dbType == "" {
		dbType = "auto"
	}
	name := "Database Backup"
	if dbType != "none" && dbType != "auto" {
		name = strings.ToUpper(dbType[:1]) + dbType[1:] + " Backup"
	}

	return ServiceBackupConfig{
		Name:            name,
		CronSchedule:    "0 2 * * *",
		TargetContainer: "tako-app-" + slug,
		DatabaseType:    dbType,
		RetentionDays:   defaultServiceRetentionDays,
		Prefix:          defaultServiceBackupPrefix(srv),
	}
}

func defaultServiceBackupPrefix(srv db.Service) string {
	return fmt.Sprintf("services/%s/backups/", cmp.Or(srv.Slug, srv.ID))
}

var errUnreadablePlans = errors.New("the stored backup plans are unreadable")

// loadServiceBackupConfigs returns the stored plans, none when nothing was ever saved.
func loadServiceBackupConfigs(ctx context.Context, orch *orchestrator.Orchestrator, serviceID string) ([]ServiceBackupConfig, error) {
	setting, err := orch.Queries().GetSetting(ctx, "service_backup_"+serviceID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && setting.Value == "") {
		return []ServiceBackupConfig{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the backup plans: %w", err)
	}

	var list []ServiceBackupConfig
	if err := json.Unmarshal([]byte(setting.Value), &list); err == nil {
		return append([]ServiceBackupConfig{}, list...), nil // [] for a stored null
	}

	// Older versions stored a single plan.
	var single ServiceBackupConfig
	if err := json.Unmarshal([]byte(setting.Value), &single); err == nil && single.CronSchedule != "" {
		if single.ID == "" {
			single.ID = "backup-default"
		}
		if single.Name == "" {
			single.Name = "Default Backup"
		}
		return []ServiceBackupConfig{single}, nil
	}
	return nil, errUnreadablePlans
}

func handleGetServiceBackup(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := orch.Queries().GetServiceByID(r.Context(), id); err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		configs, err := loadServiceBackupConfigs(r.Context(), orch, id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, configs)
	}
}

func handleUpdateServiceBackup(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		srv, err := orch.Queries().GetServiceByID(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}

		var configs []ServiceBackupConfig
		// Also allow client to pass a single object or array
		var body json.RawMessage
		if err := DecodeJSON(r, &body); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		if err := json.Unmarshal(body, &configs); err != nil {
			var single ServiceBackupConfig
			if err2 := json.Unmarshal(body, &single); err2 != nil {
				RespondError(w, http.StatusBadRequest, "invalid backup config format")
				return
			}
			configs = []ServiceBackupConfig{single}
		}

		// Normalize configs
		seen := map[string]bool{}
		for i := range configs {
			if configs[i].ID == "" {
				configs[i].ID = "backup-" + randomHexID(6)
			}
			if seen[configs[i].ID] {
				RespondError(w, http.StatusBadRequest, fmt.Sprintf("two backup plans have the ID %q", configs[i].ID))
				return
			}
			seen[configs[i].ID] = true
			if configs[i].Name == "" {
				configs[i].Name = fmt.Sprintf("Backup Plan %d", i+1)
			}
			if configs[i].RetentionDays <= 0 {
				configs[i].RetentionDays = defaultServiceRetentionDays
			}
			if configs[i].CronSchedule == "" {
				configs[i].CronSchedule = "0 2 * * *"
			}
			if err := orchestrator.ValidateCron(configs[i].CronSchedule); err != nil {
				RespondError(w, http.StatusBadRequest, fmt.Sprintf("backup plan %q: %v", configs[i].Name, err))
				return
			}
			if configs[i].TargetContainer == "" {
				configs[i].TargetContainer = "tako-app-" + srv.Slug
			}
			if configs[i].DatabaseType == "" {
				configs[i].DatabaseType = "auto"
			}
			if configs[i].Prefix == "" {
				configs[i].Prefix = defaultServiceBackupPrefix(srv)
			}
		}

		removed, err := replaceServiceBackupPlans(r.Context(), orch, id, configs)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if removed {
			databases, err := databaseBackupHealth(r.Context(), orch, time.Now().UTC())
			if err == nil {
				err = endAlertsOfDeletedPlan(r.Context(), orch, databases, id, databaseAlertTarget(id))
			}
			if err != nil {
				log.Printf("[tako-service-backups] alerts of the removed plan of service %s: %v", srv.Name, err)
			}
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_service_backup_config",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata: map[string]any{
				"totalConfigs": len(configs),
			},
		})

		RespondJSON(w, http.StatusOK, configs)
	}
}

// replaceServiceBackupPlans stores the plans. What only the server knows about them is taken from the
// stored ones, not from the request. It reports whether a plan is gone.
func replaceServiceBackupPlans(ctx context.Context, orch *orchestrator.Orchestrator, serviceID string, plans []ServiceBackupConfig) (bool, error) {
	servicePlansMu.Lock()
	defer servicePlansMu.Unlock()
	stored, err := loadServiceBackupConfigs(ctx, orch, serviceID)
	if err != nil && !errors.Is(err, errUnreadablePlans) { // replacing unreadable plans is the only way out
		return false, err
	}
	before := map[string]ServiceBackupConfig{}
	for _, p := range stored {
		before[p.ID] = p
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for i := range plans {
		p, old := &plans[i], before[plans[i].ID]
		delete(before, p.ID)
		p.LastBackupAt, p.LastBackupStatus, p.UpdatedAt = old.LastBackupAt, old.LastBackupStatus, old.UpdatedAt
		if p.UpdatedAt == "" || p.Enabled != old.Enabled || p.CronSchedule != old.CronSchedule {
			p.UpdatedAt = now
		}
	}
	return len(before) > 0, saveServiceBackupConfigs(ctx, orch, serviceID, plans)
}

func handleTriggerServiceBackup(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		srv, err := orch.Queries().GetServiceByID(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		storedConfigs, err := loadServiceBackupConfigs(r.Context(), orch, id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		// Optional request body overrides for backupId, containerName, databaseType, or destinationBucketId
		var triggerReq struct {
			BackupID            string `json:"backupId"`
			TargetContainer     string `json:"targetContainer"`
			DatabaseType        string `json:"databaseType"`
			DatabaseName        string `json:"databaseName"`
			DatabaseUser        string `json:"databaseUser"`
			DestinationBucketID string `json:"destinationBucketId"`
		}
		if err := DecodeJSON(r, &triggerReq); err != nil && !errors.Is(err, io.EOF) {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		plans := storedConfigs
		if len(plans) == 0 {
			plans = []ServiceBackupConfig{defaultServiceBackupConfig(srv)}
		}
		plan := plans[0]
		if triggerReq.BackupID != "" {
			at := slices.IndexFunc(plans, func(c ServiceBackupConfig) bool { return c.ID == triggerReq.BackupID })
			if at < 0 {
				RespondError(w, http.StatusNotFound, "backup plan not found")
				return
			}
			plan = plans[at]
		}

		run := plan
		for _, override := range []struct{ to, value *string }{
			{&run.TargetContainer, &triggerReq.TargetContainer},
			{&run.DatabaseType, &triggerReq.DatabaseType},
			{&run.DatabaseName, &triggerReq.DatabaseName},
			{&run.DatabaseUser, &triggerReq.DatabaseUser},
			{&run.DestinationBucketID, &triggerReq.DestinationBucketID},
		} {
			if *override.value != "" {
				*override.to = *override.value
			}
		}
		if run.TargetContainer == "" {
			run.TargetContainer = "tako-app-" + srv.Slug
		}
		planID := plan.ID
		if run != plan {
			planID = "" // a backup of something else says nothing about the plan
		}

		// A closed browser must not stop the backup and count as a failure.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), serviceBackupTimeout)
		defer cancel()
		res, err := runServiceBackup(ctx, orch, srv, run, planID)
		if errors.Is(err, errServiceBackupRunning) {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}

		message := "Backup saved locally (no S3 destination configured)."
		if res.BucketID != "" {
			message = "Backup saved locally and successfully uploaded to S3 destination."
		} else if res.CopyError != nil {
			message = fmt.Sprintf("Backup saved locally (S3 upload notice: %v).", res.CopyError)
		}
		RespondJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"message":      message,
			"filename":     res.Filename,
			"sizeBytes":    res.SizeBytes,
			"sizeMb":       float64(int(float64(res.SizeBytes)/(1024*1024)*100)) / 100,
			"checksum":     res.Checksum,
			"s3Synced":     res.BucketID != "",
			"bucketId":     run.DestinationBucketID,
			"lastBackup":   res.StartedAt.Format(time.RFC3339),
			"databaseType": res.DatabaseType,
			"hasDbDump":    res.HasDump,
			"container":    run.TargetContainer,
			"planName":     run.Name,
		})
	}
}

// detectDatabaseType looks at the image first. A Compose stack has none, so there the name of the
// container and the variables have to tell.
func detectDatabaseType(image string, envVars []db.ServiceEnvVar, containerName string) string {
	if t := databaseTypeNamed(image); t != "" {
		return t
	}
	if t := databaseTypeNamed(containerName); t != "" {
		return t
	}

	for _, ev := range envVars {
		k := strings.ToUpper(ev.Key)
		if strings.Contains(k, "POSTGRES") || strings.Contains(k, "PGDATA") {
			return "postgres"
		}
		if strings.Contains(k, "MYSQL") {
			return "mysql"
		}
		if strings.Contains(k, "MARIADB") {
			return "mariadb"
		}
		if strings.Contains(k, "MONGO") {
			return "mongodb"
		}
		if strings.Contains(k, "REDIS") {
			return "redis"
		}
	}

	return "none"
}

func databaseTypeNamed(name string) string {
	name = strings.ToLower(name)
	if strings.Contains(name, "postgres") || strings.Contains(name, "pgsql") {
		return "postgres"
	}
	if strings.Contains(name, "mysql") {
		return "mysql"
	}
	if strings.Contains(name, "mariadb") {
		return "mariadb"
	}
	if strings.Contains(name, "redis") || strings.Contains(name, "valkey") {
		return "redis"
	}
	if strings.Contains(name, "mongo") {
		return "mongodb"
	}
	return ""
}

func performDatabaseDump(ctx context.Context, orch *orchestrator.Orchestrator, nodeID, containerName, dbType, dbName, dbUser string, envVars []db.ServiceEnvVar) ([]byte, string, error) {
	var cmd string
	var filename string
	database, user := dumpTarget(dbType, dbName, dbUser, envVars)

	switch dbType {
	case "postgres":
		cmd = fmt.Sprintf("pg_dump -U %s -d %s --clean --if-exists", shellQuote(user), shellQuote(database))
		filename = "database_dump.sql"

	case "mysql", "mariadb":
		pass := findEnvValue(envVars, "MYSQL_PASSWORD", findEnvValue(envVars, "MYSQL_ROOT_PASSWORD", ""))
		passArg := ""
		if pass != "" {
			passArg = "-p" + shellQuote(pass)
		}

		dbArg := "--all-databases"
		if database != "" {
			dbArg = shellQuote(database)
		}
		// Without the first two options a user of one database cannot dump it, and the dump cannot be
		// restored on the server it came from. MariaDB does not have the GTID one.
		cmd = fmt.Sprintf(`d=$(command -v mysqldump || command -v mariadb-dump); g=; "$d" --help | grep -q set-gtid-purged && g=--set-gtid-purged=OFF
"$d" --no-tablespaces $g -u %s %s %s`, shellQuote(user), passArg, dbArg)
		filename = "database_dump.sql"

	case "redis":
		cmd = `r=$(mktemp) && redis-cli --rdb "$r" >&2 && cat "$r"; c=$?; rm -f "$r"; exit "$c"`
		if pass := findEnvValue(envVars, "REDIS_PASSWORD", ""); pass != "" {
			cmd = "export REDISCLI_AUTH=" + shellQuote(pass) + "; " + cmd
		}
		filename = "dump.rdb"

	case "mongodb":
		cmd = "mongodump --archive" + mongoAuth(envVars)
		filename = "mongo_dump.archive"

	default:
		return nil, "", fmt.Errorf("no dump is known for the database type %q", dbType)
	}

	out, code, err := orch.DispatchExec(ctx, nodeID, containerName, dumpScript(cmd))
	if err != nil {
		return nil, "", fmt.Errorf("the %s dump failed: %w", dbType, err)
	}
	if code != 0 {
		reason := strings.Join(strings.Fields(out), " ")
		if reason != "" {
			reason = ": " + reason[max(0, len(reason)-300):]
		}
		return nil, "", fmt.Errorf("the %s dump failed with exit code %d%s", dbType, code, strings.ToValidUTF8(reason, ""))
	}
	dump, err := readDump(out)
	if err != nil {
		return nil, "", fmt.Errorf("the %s dump %w", dbType, err)
	}
	return dump, filename, nil
}

// findEnvValue also finds a MYSQL_ variable under the MARIADB_ name that the image of MariaDB has for it.
func findEnvValue(envVars []db.ServiceEnvVar, key, fallback string) string {
	for _, ev := range envVars {
		if strings.EqualFold(ev.Key, key) && ev.Value != "" {
			if ev.IsSecret != 0 {
				if plain, err := security.Decrypt(ev.Value); err == nil {
					return plain
				}
			}
			return ev.Value
		}
	}
	if name, ok := strings.CutPrefix(key, "MYSQL_"); ok {
		return findEnvValue(envVars, "MARIADB_"+name, fallback)
	}
	return fallback
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
