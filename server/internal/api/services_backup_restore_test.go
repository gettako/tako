package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// restoreRig has a database service with one completed backup, and an agent that keeps the files it
// is sent. script answers the restore itself.
type restoreRig struct {
	*snapshotRig
	id, backup string
	mu         sync.Mutex
	commands   []string
	containers map[string]bool
	files      string
	script     func(cmd string) *takov1.AgentTaskResult
	failDeploy bool
}

func (r *restoreRig) deploy(d *takov1.DeployRequest) *takov1.AgentTaskResult {
	log := &takov1.DeployLogChunk{DeploymentId: d.GetDeploymentId(), Step: "Live", Message: "ok"}
	if r.failDeploy {
		log.Step = "Error"
		log.Message = "deployment failed"
		log.IsError = true
	}
	return &takov1.AgentTaskResult{Result: &takov1.AgentTaskResult_DeployLog{
		DeployLog: log,
	}}
}

func newRestoreRig(t *testing.T, databaseType, dump string) *restoreRig {
	t.Helper()
	old := restorePollInterval
	restorePollInterval = 5 * time.Millisecond
	t.Cleanup(func() { restorePollInterval = old })
	rig := &restoreRig{snapshotRig: newSnapshotRig(t), containers: map[string]bool{},
		script: func(string) *takov1.AgentTaskResult { return execResult("", 0) }}
	srv := rig.service(databaseType)
	rig.id = srv.ID
	rig.exec(`UPDATE services SET image = 'postgres:17', ports = '[5432]' WHERE id = ?`, srv.ID)
	rig.exec(`INSERT INTO service_env_vars (id, service_id, key, value) VALUES ('e1', ?1, 'POSTGRES_DB', 'shop'), ('e2', ?1, 'POSTGRES_USER', 'tako')`, srv.ID)
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		if d := task.GetDeploy(); d != nil {
			return rig.deploy(d)
		}
		if task.GetExec() == nil {
			return actionResult(true, "")
		}
		cmd := task.GetExec().GetCommand()
		if strings.Contains(cmd, "pg_dump") || strings.Contains(cmd, "redis-cli --rdb") {
			return dumpResult(dump)
		}
		rig.mu.Lock()
		defer rig.mu.Unlock()
		rig.commands = append(rig.commands, cmd)
		rig.containers[task.GetExec().GetContainerId()] = true
		switch {
		case strings.HasPrefix(cmd, "cat >>"):
			rig.files += string(task.GetExec().GetStdin())
		case strings.HasPrefix(cmd, "wc -c"):
			return execResult(fmt.Sprintf("%d\n", len(rig.files)), 0)
		case strings.Contains(cmd, "trap"):
			return rig.script(cmd)
		}
		return execResult("", 0)
	})
	if code, body := rig.request(http.MethodPost, "/api/v1/services/"+rig.id+"/backup", `{}`); code != http.StatusOK {
		t.Fatalf("backup = %d %s", code, body)
	}
	if err := rig.orch.DB().QueryRow("SELECT id FROM service_backups").Scan(&rig.backup); err != nil {
		t.Fatal(err)
	}
	return rig
}

func (r *restoreRig) restore(body string) (int, string) {
	return r.request(http.MethodPost, "/api/v1/services/"+r.id+"/backup/"+r.backup+"/restore", body)
}

func (r *restoreRig) sent() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.commands)
}

// ended waits for the newest restore to end.
func (r *restoreRig) ended() ServiceRestore {
	r.t.Helper()
	var last ServiceRestore
	eventually(r.t, "the restore did not end", func() bool {
		h, err := serviceBackupHistory(context.Background(), r.orch, r.id)
		if err != nil {
			r.t.Fatal(err)
		}
		if len(h.Restores) == 0 {
			return false
		}
		last = h.Restores[0]
		return last.Status != "running"
	})
	return last
}

const confirmed = `{"into":"same","service":"store","database":"shop"}`

func TestRestoreIntoTheSameService(t *testing.T) {
	dump := strings.Repeat("-- a line of the dump\n", 200_000) // needs more than one message
	rig := newRestoreRig(t, "postgresql", dump)

	path := "/api/v1/services/" + rig.id + "/backup/" + rig.backup + "/restore"
	if code, body := rig.request(http.MethodGet, path, ""); code != http.StatusOK || strings.TrimSpace(body) != `{"service":"store","database":"shop","newService":true}` {
		t.Fatalf("target = %d %s", code, body)
	}
	if code, body := rig.restore(confirmed); code != http.StatusAccepted {
		t.Fatalf("restore = %d %s", code, body)
	}
	if got := rig.ended(); got.Status != "completed" || got.Error != "" || got.ServiceID != rig.id || got.Database != "shop" {
		t.Fatalf("restore = %+v", got)
	}
	if rig.files != dump {
		t.Fatalf("%d of %d bytes reached the container", len(rig.files), len(dump))
	}
	if len(rig.containers) != 1 || !rig.containers["tako-app-store"] {
		t.Fatalf("containers = %v", rig.containers)
	}
	last := rig.commands[len(rig.commands)-1]
	if !strings.Contains(last, "psql") || !strings.Contains(last, "-U 'tako' -d 'shop'") || !strings.Contains(last, "--single-transaction") {
		t.Fatalf("script = %s", last)
	}
	var meta string
	if err := rig.orch.DB().QueryRow("SELECT metadata FROM audit_logs WHERE action = 'restore_service_backup' AND target_id = ?", rig.id).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, rig.backup) || !strings.Contains(meta, `"database":"shop"`) {
		t.Fatalf("audit = %s", meta)
	}
}

// Nothing may reach the node before the backup and the target are known to fit.
func TestRestoreRefusesWhatDoesNotFit(t *testing.T) {
	for name, c := range map[string]struct {
		body  string
		setup func(*restoreRig)
		code  int
		want  string
	}{
		"no target":        {`{}`, nil, http.StatusBadRequest, "into must be"},
		"not confirmed":    {`{"into":"same"}`, nil, http.StatusConflict, "the database shop of store"},
		"other service":    {`{"into":"same","service":"other","database":"shop"}`, nil, http.StatusConflict, "not confirmed"},
		"other database":   {`{"into":"same","service":"store","database":"crm"}`, nil, http.StatusConflict, "not confirmed"},
		"other engine":     {confirmed, func(r *restoreRig) { r.exec("UPDATE services SET database_type = 'mysql'") }, http.StatusConflict, "backup of postgres and the service runs mysql"},
		"failed backup":    {confirmed, func(r *restoreRig) { r.exec("UPDATE service_backups SET status = 'failed'") }, http.StatusConflict, "did not complete"},
		"archive gone":     {confirmed, func(r *restoreRig) { r.removeArchives() }, http.StatusConflict, "no copy in S3"},
		"changed database": {confirmed, func(r *restoreRig) { r.exec("UPDATE service_env_vars SET value = 'crm' WHERE key = 'POSTGRES_DB'") }, http.StatusConflict, "the database crm"},
		"service busy": {confirmed, func(r *restoreRig) {
			release, _ := r.orch.HoldService(r.id)
			r.t.Cleanup(release)
		}, http.StatusConflict, "wait for it to end"},
		"backup of another service": {confirmed, func(r *restoreRig) { r.backup = "sb-other" }, http.StatusNotFound, "backup not found"},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newRestoreRig(t, "postgresql", "-- dump")
			if c.setup != nil {
				c.setup(rig)
			}
			if code, body := rig.restore(c.body); code != c.code || !strings.Contains(body, c.want) {
				t.Errorf("restore = %d %s, want %d with %q", code, body, c.code, c.want)
			}
			if n := rig.sent(); n != 0 {
				t.Errorf("%d commands reached the node: %v", n, rig.commands)
			}
			var restores int
			if err := rig.orch.DB().QueryRow("SELECT COUNT(*) FROM service_restores").Scan(&restores); err != nil || restores != 0 {
				t.Errorf("%d restores recorded, %v", restores, err)
			}
		})
	}
}

func (r *restoreRig) removeArchives() {
	files, _ := filepath.Glob(filepath.Join(r.dir, "service-*.tar.gz"))
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			r.t.Fatal(err)
		}
	}
}

func TestFailedRestoreSaysWhatStateTheDataIsIn(t *testing.T) {
	for name, c := range map[string]struct {
		result *takov1.AgentTaskResult
		want   string
	}{
		"before writing": {execResult("ERROR: syntax error", 3), "ERROR: syntax error. The data of store was not changed."},
		"halfway":        {execResult(restoreWrites+"\nERROR 1064", 1), "ERROR 1064. The restore stopped halfway: store now has a part of the old and a part of the restored data"},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newRestoreRig(t, "postgresql", "-- dump")
			rig.script = func(string) *takov1.AgentTaskResult { return c.result }
			if code, body := rig.restore(confirmed); code != http.StatusAccepted {
				t.Fatalf("restore = %d %s", code, body)
			}
			if got := rig.ended(); got.Status != "failed" || got.Error != c.want {
				t.Fatalf("restore = %+v", got)
			}
			// The service is free again.
			eventually(t, "the service stayed held", func() bool {
				release, ok := rig.orch.HoldService(rig.id)
				if ok {
					release()
				}
				return ok
			})
		})
	}

	t.Run("damaged archive", func(t *testing.T) {
		rig := newRestoreRig(t, "postgresql", "-- dump")
		rig.exec("UPDATE service_backups SET checksum = 'other'")
		rig.restore(confirmed)
		if got := rig.ended(); got.Status != "failed" || !strings.Contains(got.Error, "checksum") || !strings.HasSuffix(got.Error, "was not changed.") || rig.sent() != 0 {
			t.Fatalf("restore = %+v, commands %v", got, rig.commands)
		}
	})

	t.Run("restart", func(t *testing.T) {
		rig := newRestoreRig(t, "postgresql", "-- dump")
		rig.exec("INSERT INTO service_restores (id, service_id, source_service_id, backup_id, started_at) VALUES ('r', ?1, ?1, 'b', '2026-12-20T02:00:00Z')", rig.id)
		failInterruptedServiceRestores(context.Background(), rig.orch)
		if got := rig.ended(); got.Status != "failed" || !strings.Contains(got.Error, "check it") {
			t.Fatalf("restore = %+v", got)
		}
	})
}

func TestRestoreIntoANewService(t *testing.T) {
	rig := newRestoreRig(t, "postgresql", "-- dump")
	code, body := rig.restore(`{"into":"new"}`)
	if code != http.StatusAccepted || !strings.Contains(body, `"serviceName":"store restored"`) {
		t.Fatalf("restore = %d %s", code, body)
	}
	var id, slug, image string
	if err := rig.orch.DB().QueryRow("SELECT id, slug, image FROM services WHERE name = 'store restored'").Scan(&id, &slug, &image); err != nil {
		t.Fatal(err)
	}
	got := rig.ended()
	if got.Status != "completed" || got.ServiceID != id || image != "postgres:17" {
		t.Fatalf("restore = %+v, image %s", got, image)
	}
	if len(rig.containers) != 1 || !rig.containers["tako-app-"+slug] {
		t.Fatalf("containers = %v, the original must stay untouched", rig.containers)
	}
	var db string
	if err := rig.orch.DB().QueryRow("SELECT value FROM service_env_vars WHERE service_id = ? AND key = 'POSTGRES_DB'", id).Scan(&db); err != nil || db != "shop" {
		t.Fatalf("POSTGRES_DB = %q, %v", db, err)
	}
}

func TestRestoreIntoANewServiceThatDoesNotStart(t *testing.T) {
	rig := newRestoreRig(t, "postgresql", "-- dump")
	rig.failDeploy = true
	if code, body := rig.restore(`{"into":"new"}`); code != http.StatusAccepted {
		t.Fatalf("restore = %d %s", code, body)
	}
	if got := rig.ended(); got.Status != "failed" || !strings.HasSuffix(got.Error, "store was not touched.") || rig.sent() != 0 {
		t.Fatalf("restore = %+v, commands %v", got, rig.commands)
	}
}
