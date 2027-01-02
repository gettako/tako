package api

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

const (
	restoreTimeout     = time.Hour
	restoreDeployWait  = 20 * time.Minute
	backupHistoryLimit = 200
)

var restorePollInterval = 2 * time.Second

// ServiceBackupRun is one backup of a database.
type ServiceBackupRun struct {
	ID        string `json:"id"`
	StartedAt string `json:"startedAt"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	SizeBytes int64  `json:"sizeBytes"`
	BucketID  string `json:"bucketId,omitempty"`

	planID, filename, key, checksum string
}

// ServiceRestore is one restore of a backup, into the service it is from or into a new one.
type ServiceRestore struct {
	ID          string `json:"id"`
	BackupID    string `json:"backupId"`
	ServiceID   string `json:"serviceId"`
	ServiceName string `json:"serviceName"`
	Database    string `json:"database"`
	Status      string `json:"status"`
	Step        string `json:"step"`
	Error       string `json:"error,omitempty"`
	StartedAt   string `json:"startedAt"`
	CompletedAt string `json:"completedAt,omitempty"`
}

// ServiceBackupHistory lists the backups of a service and the restores of them, newest first.
type ServiceBackupHistory struct {
	Backups  []ServiceBackupRun `json:"backups"`
	Restores []ServiceRestore   `json:"restores"`
}

// ServiceRestoreTarget is what a restore into the same service replaces. A restore has to repeat it.
type ServiceRestoreTarget struct {
	Service string `json:"service"`
	// Database is empty when the dump replaces all databases of the server.
	Database string `json:"database"`
	// NewService says whether the backup can also go into a new service.
	NewService bool `json:"newService"`

	engine, user, container, dumpFile string
}

// errRestoreRefused marks a backup or target that does not fit. Nothing was touched.
type errRestoreRefused string

func (e errRestoreRefused) Error() string { return string(e) }

func registerServiceRestoreRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Get("/{id}/backup/history", handleServiceBackupHistory(orch))
	r.With(RequireAdmin).Get("/{id}/backup/{backupId}/restore", handleServiceRestoreTarget(orch))
	r.With(RequireAdmin).Post("/{id}/backup/{backupId}/restore", handleServiceRestore(orch))
}

const serviceBackupColumns = "SELECT id, started_at, status, error_message, size_bytes, s3_bucket_id, s3_key, plan_id, filename, checksum FROM service_backups"

func scanServiceBackup(row interface{ Scan(...any) error }) (b ServiceBackupRun, err error) {
	err = row.Scan(&b.ID, &b.StartedAt, &b.Status, &b.Error, &b.SizeBytes, &b.BucketID, &b.key, &b.planID, &b.filename, &b.checksum)
	return b, err
}

func serviceBackupHistory(ctx context.Context, orch *orchestrator.Orchestrator, serviceID string) (ServiceBackupHistory, error) {
	h := ServiceBackupHistory{Backups: []ServiceBackupRun{}, Restores: []ServiceRestore{}}
	rows, err := orch.DB().QueryContext(ctx, serviceBackupColumns+" WHERE service_id = ? ORDER BY started_at DESC, rowid DESC LIMIT ?", serviceID, backupHistoryLimit)
	if err != nil {
		return h, err
	}
	for rows.Next() {
		var b ServiceBackupRun
		if b, err = scanServiceBackup(rows); err != nil {
			break
		}
		h.Backups = append(h.Backups, b)
	}
	if err := errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return h, err
	}
	if rows, err = orch.DB().QueryContext(ctx, `
		SELECT r.id, r.backup_id, r.service_id, s.name, r.database_name, r.status, r.step, r.error_message, r.started_at, r.completed_at
		FROM service_restores r JOIN services s ON s.id = r.service_id
		WHERE r.source_service_id = ?1 OR r.service_id = ?1 ORDER BY r.started_at DESC, r.rowid DESC LIMIT 20`, serviceID); err != nil {
		return h, err
	}
	for rows.Next() {
		var s ServiceRestore
		if err = rows.Scan(&s.ID, &s.BackupID, &s.ServiceID, &s.ServiceName, &s.Database, &s.Status, &s.Step, &s.Error, &s.StartedAt, &s.CompletedAt); err != nil {
			break
		}
		h.Restores = append(h.Restores, s)
	}
	return h, errors.Join(err, rows.Err(), rows.Close())
}

func handleServiceBackupHistory(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		history, err := serviceBackupHistory(r.Context(), orch, srv.ID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, history)
	}
}

// restoreRequest reads the service, the backup and what a restore would replace, or answers why not.
func restoreRequest(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator) (srv db.Service, b ServiceBackupRun, target ServiceRestoreTarget, ok bool) {
	srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		RespondError(w, http.StatusNotFound, "service not found")
		return srv, b, target, false
	}
	b, err = scanServiceBackup(orch.DB().QueryRowContext(r.Context(), serviceBackupColumns+" WHERE id = ? AND service_id = ?", chi.URLParam(r, "backupId"), srv.ID))
	if errors.Is(err, sql.ErrNoRows) {
		RespondError(w, http.StatusNotFound, "backup not found")
		return srv, b, target, false
	}
	if err == nil {
		target, err = serviceRestoreTarget(r.Context(), orch, srv, b)
	}
	if err != nil {
		status := http.StatusBadGateway
		if errors.As(err, new(errRestoreRefused)) {
			status = http.StatusConflict
		}
		RespondError(w, status, err.Error())
		return srv, b, target, false
	}
	return srv, b, target, true
}

func handleServiceRestoreTarget(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, _, target, ok := restoreRequest(w, r, orch); ok {
			RespondJSON(w, http.StatusOK, target)
		}
	}
}

func handleServiceRestore(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Into     string  `json:"into"`
			Service  string  `json:"service"`
			Database *string `json:"database"`
		}
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if req.Into != "same" && req.Into != "new" {
			RespondError(w, http.StatusBadRequest, `into must be "same" or "new"`)
			return
		}
		source, backup, target, ok := restoreRequest(w, r, orch)
		if !ok {
			return
		}
		if orch.GetAgentSession(source.NodeID) == nil {
			RespondError(w, http.StatusConflict, "the node of the service is offline")
			return
		}

		srv, release := source, func() {}
		if req.Into == "new" {
			if !target.NewService {
				RespondError(w, http.StatusConflict, "this backup can only go back into its own service")
				return
			}
			created, err := createRestoredService(r.Context(), orch, source)
			if err != nil {
				RespondError(w, deployErrorStatus(err), err.Error())
				return
			}
			srv = *created
		} else {
			if req.Service != target.Service || req.Database == nil || *req.Database != target.Database {
				RespondError(w, http.StatusConflict, fmt.Sprintf("not confirmed: this restore replaces %s of %s", databaseLabel(target.Database), target.Service))
				return
			}
			// A deploy or a move that starts from here on waits, a manual stop is refused.
			if release, ok = orch.HoldService(srv.ID); !ok {
				RespondError(w, http.StatusConflict, "a deployment, a start or stop, or another restore of this service is running, wait for it to end")
				return
			}
		}

		restore := ServiceRestore{
			ID: "sr-" + randomHexID(8), BackupID: backup.ID, ServiceID: srv.ID, ServiceName: srv.Name, Database: target.Database,
			Status: "running", Step: "Reading the backup", StartedAt: time.Now().UTC().Format(time.RFC3339),
		}
		if _, err := orch.DB().ExecContext(r.Context(), `
			INSERT INTO service_restores (id, service_id, source_service_id, backup_id, database_name, step, started_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			restore.ID, srv.ID, source.ID, backup.ID, restore.Database, restore.Step, restore.StartedAt); err != nil {
			release()
			RespondError(w, http.StatusInternalServerError, "could not record the restore: "+err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "restore_service_backup", TargetType: "service", TargetID: srv.ID, TargetName: srv.Name,
			Metadata: map[string]any{
				"restoreId": restore.ID, "backupId": backup.ID, "backupAt": backup.StartedAt, "filename": backup.filename,
				"sourceService": source.Name, "newService": req.Into == "new", "database": target.Database, "databaseType": target.engine,
			},
		})

		// A closed browser must not stop the restore halfway.
		ctx := context.WithoutCancel(r.Context())
		go func() {
			err := runServiceRestore(ctx, orch, restore.ID, source, srv, backup, target, release)
			status, message := "completed", ""
			if err != nil {
				status, message = "failed", err.Error()
				log.Printf("[tako-service-backups] restore %s into service %s: %v", restore.ID, srv.Name, err)
			}
			finishServiceRestore(ctx, orch, restore.ID, status, message)
		}()
		RespondJSON(w, http.StatusAccepted, restore)
	}
}

func databaseLabel(name string) string {
	if name == "" {
		return "all data"
	}
	return "the database " + name
}

func finishServiceRestore(ctx context.Context, orch *orchestrator.Orchestrator, id, status, message string) {
	if _, err := orch.DB().ExecContext(ctx, "UPDATE service_restores SET status = ?, error_message = ?, completed_at = ? WHERE id = ?",
		status, message, time.Now().UTC().Format(time.RFC3339), id); err != nil {
		log.Printf("[tako-service-backups] could not record the end of restore %s: %v", id, err)
	}
}

// failInterruptedServiceRestores ends the restores this server was running when it stopped.
func failInterruptedServiceRestores(ctx context.Context, orch *orchestrator.Orchestrator) {
	if _, err := orch.DB().ExecContext(ctx, "UPDATE service_restores SET status = 'failed', error_message = ?, completed_at = ? WHERE status = 'running'",
		"Tako restarted during the restore. The data may be the old, the restored or a mix, so check it before you use it.", time.Now().UTC().Format(time.RFC3339)); err != nil {
		log.Printf("[tako-service-backups] could not close the interrupted restores: %v", err)
	}
}

type serviceBackupManifest struct {
	DatabaseType string  `json:"databaseType"`
	DatabaseName *string `json:"databaseName"` // missing in archives of older versions
	DatabaseUser string  `json:"databaseUser"`
	HasDbDump    bool    `json:"hasDbDump"`
	DbDumpFile   string  `json:"dbDumpFile"`
	Container    string  `json:"container"`
}

// serviceRestoreTarget reads the backup and says what it would replace in srv.
func serviceRestoreTarget(ctx context.Context, orch *orchestrator.Orchestrator, srv db.Service, b ServiceBackupRun) (ServiceRestoreTarget, error) {
	target := ServiceRestoreTarget{Service: srv.Name}
	if b.Status != "completed" {
		return target, errRestoreRefused("this backup did not complete, so there is nothing to restore")
	}
	archive, err := openServiceBackup(ctx, orch, b)
	if err != nil {
		return target, err
	}
	defer archive.Close()
	var m serviceBackupManifest
	if err := readArchiveFile(archive, "service-manifest.json", func(r io.Reader, _ int64) error {
		return json.NewDecoder(io.LimitReader(r, 16<<20)).Decode(&m)
	}); err != nil {
		return target, fmt.Errorf("could not read the backup: %w", err)
	}
	if !m.HasDbDump {
		return target, errRestoreRefused("this backup has no database dump, only the settings of the service")
	}
	engine, err := backupDatabaseType(ServiceBackupConfig{DatabaseType: m.DatabaseType}, srv, nil)
	if err != nil {
		return target, errRestoreRefused(err.Error())
	}
	if srv.DatabaseType != "" {
		now, err := backupDatabaseType(ServiceBackupConfig{}, srv, nil)
		if err != nil || !sameEngine(engine, now) {
			return target, errRestoreRefused(fmt.Sprintf("this is a backup of %s and the service runs %s", engine, srv.DatabaseType))
		}
	}

	name, user := "", m.DatabaseUser
	if m.DatabaseName != nil {
		name = *m.DatabaseName
	} else { // the plan is the only place that says so
		plans, err := loadServiceBackupConfigs(ctx, orch, srv.ID)
		if err != nil {
			return target, err
		}
		for _, p := range plans {
			if p.ID == b.planID {
				name, user = p.DatabaseName, p.DatabaseUser
			}
		}
	}
	envVars, err := orch.Queries().ListServiceEnvVars(ctx, srv.ID)
	if err != nil {
		return target, fmt.Errorf("could not read the environment variables: %w", err)
	}
	target.engine, target.dumpFile, target.container = engine, m.DbDumpFile, m.Container
	target.Database, target.user = dumpTarget(engine, name, user, envVars)
	// A new service is made from the image and variables of this one. A dump of all MySQL databases
	// brings the users of the old server along, and with them other passwords.
	stable := "tako-app-" + srv.Slug
	target.NewService = srv.Type == "database" && srv.Image != "" && m.Container == stable &&
		(target.Database != "" || !sameEngine(engine, "mysql"))
	return target, nil
}

func sameEngine(a, b string) bool {
	family := func(s string) string { return strings.Replace(s, "mariadb", "mysql", 1) }
	return family(a) == family(b)
}

// openServiceBackup opens the archive on this server, or the copy in S3 without one.
func openServiceBackup(ctx context.Context, orch *orchestrator.Orchestrator, b ServiceBackupRun) (io.ReadCloser, error) {
	if !isSafeSnapshotFilename(b.filename) {
		return nil, errRestoreRefused("unsafe file name")
	}
	f, err := os.Open(filepath.Join(getBackupDir(), b.filename))
	if err == nil || !os.IsNotExist(err) {
		return f, err
	}
	if b.BucketID == "" {
		return nil, errRestoreRefused("the archive is not on this server any more, and it has no copy in S3")
	}
	bucket := selectTargetS3Bucket(ctx, orch, b.BucketID)
	if bucket == nil || bucket.ID != b.BucketID {
		return nil, errRestoreRefused("the S3 bucket holding the copy is not configured any more")
	}
	resp, err := openS3Object(ctx, bucket, cmp.Or(b.key, b.filename))
	if err != nil {
		return nil, fmt.Errorf("could not read the copy in S3: %w", err)
	}
	return resp.Body, nil
}

// readArchiveFile hands one file of a .tar.gz to read, with its size.
func readArchiveFile(archive io.Reader, name string, read func(io.Reader, int64) error) error {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%s is missing", name)
		}
		if err != nil {
			return err
		}
		if header.Name == name {
			return read(tr, header.Size)
		}
	}
}

// fetchServiceBackup puts the archive into a temporary file and compares it with its checksum, so
// that a damaged one is found before anything is written.
func fetchServiceBackup(ctx context.Context, orch *orchestrator.Orchestrator, b ServiceBackupRun) (*os.File, error) {
	archive, err := openServiceBackup(ctx, orch, b)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	tmp, err := os.CreateTemp(getBackupDir(), ".restore-*")
	if err != nil {
		return nil, err
	}
	_ = os.Remove(tmp.Name()) // the open file stays readable and is gone with it
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(archive, maxSnapshotBytes+1))
	if err == nil && n > maxSnapshotBytes {
		err = fmt.Errorf("it is larger than the limit of %d bytes", maxSnapshotBytes)
	}
	if err == nil && b.checksum != "" && hex.EncodeToString(sum.Sum(nil)) != b.checksum {
		err = errors.New("its checksum is wrong, so the file changed since it was made")
	}
	if err == nil {
		_, err = tmp.Seek(0, io.SeekStart)
	}
	if err != nil {
		_ = tmp.Close()
		return nil, err
	}
	return tmp, nil
}

// createRestoredService makes a copy of a database service with data of its own: no volume, port or
// domain of the original comes along.
func createRestoredService(ctx context.Context, orch *orchestrator.Orchestrator, source db.Service) (*db.Service, error) {
	envVars, err := orch.Queries().ListServiceEnvVars(ctx, source.ID)
	if err != nil {
		return nil, fmt.Errorf("could not read the environment variables: %w", err)
	}
	env, secret := map[string]string{}, map[string]bool{}
	for _, v := range envVars {
		env[v.Key], secret[v.Key] = v.Value, v.IsSecret != 0
		if v.IsSecret != 0 {
			if env[v.Key], err = security.Decrypt(v.Value); err != nil {
				return nil, fmt.Errorf("could not read the variable %s: %w", v.Key, err)
			}
		}
	}
	var ports []int32
	_ = json.Unmarshal([]byte(source.Ports), &ports)
	private := false
	return orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: source.ProjectID, NodeID: source.NodeID, Name: source.Name + " restored",
		Slug: source.Slug + "-restored-" + randomHexID(2), Type: "database", Image: source.Image, Ports: ports,
		DatabaseType: source.DatabaseType, DatabaseVersion: source.DatabaseVersion, RegistryID: source.RegistryID,
		EnvironmentVars: env, SecretEnv: secret, PublishToHost: &private,
		CPULimit: &source.CpuLimit, MemoryLimitMB: &source.MemoryLimitMb,
	})
}

// runServiceRestore restores a backup of source into srv. Its error ends with the state the data is in.
func runServiceRestore(ctx context.Context, orch *orchestrator.Orchestrator, id string, source, srv db.Service, b ServiceBackupRun, target ServiceRestoreTarget, release func()) error {
	defer func() {
		if release != nil {
			release()
		}
	}()
	step := func(name string) {
		if _, err := orch.DB().ExecContext(ctx, "UPDATE service_restores SET step = ? WHERE id = ?", name, id); err != nil {
			log.Printf("[tako-service-backups] restore %s: %v", id, err)
		}
	}
	isNew := srv.ID != source.ID
	untouched := "The data of " + srv.Name + " was not changed."
	if isNew {
		untouched = srv.Name + " stays without the data, and " + source.Name + " was not touched."
	}
	unchanged := func(err error) error { return fmt.Errorf("%w. %s", err, untouched) }

	archive, err := fetchServiceBackup(ctx, orch, b)
	if err != nil {
		return unchanged(fmt.Errorf("could not read the backup: %w", err))
	}
	defer archive.Close()

	if isNew {
		step("Starting " + srv.Name)
		target.container = "tako-app-" + srv.Slug
		if release, err = startRestoredService(ctx, orch, srv, target.engine); err != nil {
			return unchanged(err)
		}
	}

	envVars, err := orch.Queries().ListServiceEnvVars(ctx, srv.ID)
	if err != nil {
		return unchanged(fmt.Errorf("could not read the environment variables: %w", err))
	}
	step("Copying the dump to the container")
	file := "/tmp/tako-" + id
	if err := readArchiveFile(archive, target.dumpFile, func(r io.Reader, size int64) error {
		return copyIntoContainer(ctx, orch, srv.NodeID, target.container, file, r, size)
	}); err != nil {
		_, _, _ = orch.DispatchExecInput(ctx, srv.NodeID, target.container, "rm -f "+shellQuote(file), nil, time.Minute)
		return unchanged(fmt.Errorf("could not copy the dump to the container: %w", err))
	}

	step("Replacing the data")
	out, code, err := orch.DispatchExecInput(ctx, srv.NodeID, target.container,
		restoreScript(file, target.engine, target.Database, target.user, envVars), nil, restoreTimeout)
	if err != nil {
		return fmt.Errorf("lost sight of the restore: %w. It may still finish in the container, so check the data of %s before you use it", err, srv.Name)
	}
	if code == 0 {
		return nil
	}
	reason, wrote := restoreFailure(out)
	if reason == "" {
		reason = fmt.Sprintf("exit code %d", code)
	}
	if !wrote {
		return unchanged(errors.New(reason))
	}
	return fmt.Errorf("%s. The restore stopped halfway: %s now has a part of the old and a part of the restored data", reason, srv.Name)
}

// startRestoredService deploys the new service, waits until its database takes connections and holds
// the service.
func startRestoredService(ctx context.Context, orch *orchestrator.Orchestrator, srv db.Service, engine string) (release func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, restoreDeployWait)
	defer cancel()
	wait := func() error {
		select {
		case <-ctx.Done():
			return errors.New("the new service did not start in time")
		case <-time.After(restorePollInterval):
			return nil
		}
	}
	deployment, err := orch.TriggerDeploy(ctx, srv.ID)
	if err != nil {
		return nil, fmt.Errorf("the new service was not deployed: %w", err)
	}
	for {
		var status string
		if err := orch.DB().QueryRowContext(ctx, "SELECT status FROM deployments WHERE id = ?", deployment.ID).Scan(&status); err != nil {
			return nil, fmt.Errorf("could not read the deployment of the new service: %w", err)
		}
		if status == "failed" || status == "cancelled" {
			return nil, errors.New("the deployment of the new service did not succeed, its log says why")
		}
		if status != "queued" && status != "building" && status != "deploying" {
			break
		}
		if err := wait(); err != nil {
			return nil, err
		}
	}
	for {
		_, code, err := orch.DispatchExecInput(ctx, srv.NodeID, "tako-app-"+srv.Slug, databaseReadyScript(engine), nil, time.Minute)
		if err == nil && code == 0 {
			if release, ok := orch.HoldService(srv.ID); ok {
				return release, nil
			}
		}
		if err := wait(); err != nil {
			return nil, err
		}
	}
}

func copyIntoContainer(ctx context.Context, orch *orchestrator.Orchestrator, nodeID, container, file string, r io.Reader, size int64) error {
	run := func(cmd string, stdin []byte) (string, error) {
		out, code, err := orch.DispatchExecInput(ctx, nodeID, container, cmd, stdin, 5*time.Minute)
		out = strings.TrimSpace(out)
		if err == nil && code != 0 {
			err = errors.New(out)
		}
		return out, err
	}
	name := shellQuote(file)
	if _, err := run("umask 077; : >"+name, nil); err != nil {
		return err
	}
	chunk := make([]byte, orchestrator.MaxExecInput)
	for {
		n, err := io.ReadFull(r, chunk)
		if n > 0 {
			if _, err := run("cat >>"+name, append([]byte(nil), chunk[:n]...)); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	out, err := run("wc -c <"+name, nil)
	if err != nil {
		return err
	}
	if got, err := strconv.ParseInt(out, 10, 64); err != nil || got != size {
		return fmt.Errorf("%s of %d bytes arrived. An agent older than this server cannot receive a dump, update the node first", out, size)
	}
	return nil
}
