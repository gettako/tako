package api

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func (r *snapshotRig) request(method, path, body string) (int, string) {
	r.t.Helper()
	w := httptest.NewRecorder()
	r.router.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w.Code, w.Body.String()
}

func (r *snapshotRig) service(databaseType string) db.Service {
	r.t.Helper()
	ctx := context.Background()
	_, _ = r.orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-b", Name: "node-b", Status: "online"})
	_, _ = r.orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "proj-b", Name: "B", Slug: "b", Environment: "production", Tags: "[]"})
	srv, err := r.orch.Queries().CreateService(ctx, db.CreateServiceParams{ID: "srv-b", ProjectID: "proj-b", NodeID: "node-b", Name: "store", Slug: "store", Type: "database", DatabaseType: databaseType, Status: "healthy", Ports: "[]"})
	if err != nil {
		r.t.Fatal(err)
	}
	return srv
}

// agent answers every task of node-b with reply. A nil result leaves the task unanswered.
func (r *snapshotRig) agent(reply func(*takov1.MasterTask) *takov1.AgentTaskResult) {
	tasks := make(chan *takov1.MasterTask, 10)
	sess := r.orch.RegisterAgentSession("node-b", tasks)
	r.t.Cleanup(func() { r.orch.UnregisterAgentSession("node-b"); close(tasks) })
	go func() {
		for task := range tasks {
			if res := reply(task); res != nil {
				res.TaskId = task.GetTaskId()
				sess.HandleResult(res)
			}
		}
	}()
}

func actionResult(ok bool, msg string) *takov1.AgentTaskResult {
	return &takov1.AgentTaskResult{Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg}}}
}

func execResult(out string, code int32) *takov1.AgentTaskResult {
	return &takov1.AgentTaskResult{Result: &takov1.AgentTaskResult_ExecResult{ExecResult: &takov1.ExecCommandResponse{Output: out, ExitCode: code}}}
}

func TestSnapshotsInOneSecondGetTheirOwnArchive(t *testing.T) {
	rig := newSnapshotRig(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if _, _, _, err := createSnapshotArchive(context.Background(), rig.orch, now); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	files, _ := filepath.Glob(filepath.Join(rig.dir, "*"))
	if len(files) != 3 {
		t.Fatalf("files = %v, want 3 archives and nothing else", files)
	}
	for _, path := range files {
		f, _ := os.Open(path)
		gz, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		tr := tar.NewReader(gz)
		if h, err := tr.Next(); err != nil || h.Name != "tako.db" {
			t.Fatalf("%s: %v %v", path, h, err)
		}
		if _, err := io.Copy(io.Discard, tr); err != nil {
			t.Errorf("%s is damaged: %v", path, err)
		}
		_ = f.Close()
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("disk error") }

func TestArchiveThatFailsLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	for name, e := range map[string]archiveEntry{
		"read error": {"a", 10, failingReader{}},
		"too short":  {"a", 10, strings.NewReader("abc")},
	} {
		if err := writeTarGz(filepath.Join(dir, "x.tar.gz"), time.Now(), e); err == nil {
			t.Errorf("%s: reported success", name)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestFailingScheduledSnapshotIsNotRetriedEveryTick(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	rig := newSnapshotRig(t)
	rig.set("backup_schedule", map[string]any{"frequency": "hourly"})
	if err := os.Chmod(rig.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rig.dir, 0o700) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	StartBackupScheduler(ctx, rig.orch, 5*time.Millisecond)
	failure := func() string {
		s, _ := rig.orch.Queries().GetSetting(ctx, lastSnapshotFailureKey)
		return s.Value
	}
	for deadline := time.Now().Add(5 * time.Second); failure() == ""; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the failure was not recorded")
		}
	}
	if _, err := rig.orch.DB().Exec("DELETE FROM cluster_settings WHERE key = ?", lastSnapshotFailureKey); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if failure() != "" {
		t.Error("the snapshot was tried again within the hour")
	}
}

func TestSavingTheScheduleKeepsTheLastBackup(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.set("backup_schedule", map[string]any{"frequency": "daily", "lastBackupAt": "2026-12-20T02:00:00Z", "lastBackupStatus": "success"})
	stored := func() map[string]any {
		var m map[string]any
		s, _ := rig.orch.Queries().GetSetting(context.Background(), "backup_schedule")
		_ = json.Unmarshal([]byte(s.Value), &m)
		return m
	}
	if code, body := rig.request(http.MethodPut, "/api/v1/settings/backup_schedule", `{"value":{"enabled":false,"frequency":"weekly"}}`); code != http.StatusOK {
		t.Fatalf("save = %d %s", code, body)
	}
	if got := stored(); got["lastBackupAt"] != "2026-12-20T02:00:00Z" || got["frequency"] != "weekly" {
		t.Fatalf("after a save: %v", got)
	}
	recordScheduledBackup(context.Background(), rig.orch, "2026-12-21T02:00:00Z")
	if got := stored(); got["lastBackupAt"] != "2026-12-21T02:00:00Z" || got["frequency"] != "weekly" || got["enabled"] != false {
		t.Fatalf("after a snapshot: %v", got)
	}
}

func TestS3ObjectURL(t *testing.T) {
	for _, c := range []struct {
		endpoint, bucket string
		path             *bool
		want             string
	}{
		{"https://s3.eu-west-1.amazonaws.com/", "b", nil, "https://s3.eu-west-1.amazonaws.com/b/a%20b/c"},
		{"https://s3.eu-west-1.amazonaws.com", "b", new(true), "https://s3.eu-west-1.amazonaws.com/b/a%20b/c"},
		{"https://s3.eu-west-1.amazonaws.com", "b", new(false), "https://b.s3.eu-west-1.amazonaws.com/a%20b/c"},
		{"s3.example.com:9000", "b", new(false), "https://b.s3.example.com:9000/a%20b/c"},
		{"https://s3.example.com", "dotted.name", new(false), "https://s3.example.com/dotted.name/a%20b/c"},
		{"http://10.0.0.5:9000", "b", new(false), "http://10.0.0.5:9000/b/a%20b/c"},
		{"http://minio:9000", "b", new(false), "http://minio:9000/b/a%20b/c"},
		{"https://acc.r2.cloudflarestorage.com", "b", new(false), "https://acc.r2.cloudflarestorage.com/b/a%20b/c"},
	} {
		b := &S3BucketConfig{Endpoint: c.endpoint, Bucket: c.bucket, ForcePathStyle: c.path, AccessKeyID: "k", SecretAccessKey: "s"}
		if got := b.objectURL("a b/c"); got != c.want {
			t.Errorf("%s: got %s, want %s", c.endpoint, got, c.want)
		}
		if signed, err := generateS3PresignedURL(b, http.MethodGet, "a b/c", time.Hour); err != nil || !strings.HasPrefix(signed, c.want+"?") {
			t.Errorf("presigned %s, %v", signed, err)
		}
	}
}

func TestServiceBackupReportsWhatHappened(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("mysql")
	sealed, err := security.Encrypt("it's secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.orch.Queries().CreateServiceEnvVar(context.Background(), db.CreateServiceEnvVarParams{ID: "ev", ServiceID: srv.ID, Key: "MYSQL_ROOT_PASSWORD", Value: sealed, IsSecret: 1}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var command string
	result := dumpResult("-- dump")
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		mu.Lock()
		defer mu.Unlock()
		if exec := task.GetExec(); exec != nil {
			command = exec.GetCommand()
			return result
		}
		return actionResult(true, "")
	})
	path := "/api/v1/services/" + srv.ID + "/backup"

	code, body := rig.request(http.MethodPost, path, `{}`)
	if code != http.StatusOK || !strings.Contains(body, `"s3Synced":false`) || !strings.Contains(body, "no S3 destination configured") || !strings.Contains(body, `"hasDbDump":true`) {
		t.Fatalf("local backup = %d %s", code, body)
	}
	if !strings.Contains(command, `-p'it'\''s secret'`) {
		t.Errorf("the dump did not get the decrypted password: %s", command)
	}

	// #325: a run without a plan does not leave one behind.
	if _, body := rig.request(http.MethodGet, path, ""); body != "[]\n" {
		t.Errorf("a manual run invented a plan: %s", body)
	}
	if code, body := rig.request(http.MethodPut, path, `[{"id":"p","databaseType":"mysql"}]`); code != http.StatusOK {
		t.Fatalf("save plan = %d %s", code, body)
	}

	for name, res := range map[string]*takov1.AgentTaskResult{"failed": execResult("", 2), "empty": dumpResult(""), "silent": execResult("", 0), "cut off": execResult("9\nLS0gZHU=\n", 0)} {
		mu.Lock()
		result = res
		mu.Unlock()
		before, _ := filepath.Glob(filepath.Join(rig.dir, "service-*"))
		if code, body := rig.request(http.MethodPost, path, `{}`); code != http.StatusBadGateway {
			t.Errorf("%s dump = %d %s, want 502", name, code, body)
		}
		if after, _ := filepath.Glob(filepath.Join(rig.dir, "service-*")); len(after) != len(before) {
			t.Errorf("%s dump left an archive", name)
		}
		if _, body := rig.request(http.MethodGet, path, ""); !strings.Contains(body, `"lastBackupStatus":"failed"`) {
			t.Errorf("%s dump is not recorded: %s", name, body)
		}
	}
}

// #325: plans that cannot be read are an error, not an empty list that the next save would replace.
func TestUnreadableServiceBackupPlansAreAnError(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("none")
	path, key := "/api/v1/services/"+srv.ID+"/backup", "service_backup_"+srv.ID
	for stored, want := range map[string]int{`[]`: 200, `null`: 200, `{"cronSchedule":"0 3 * * *"}`: 200, `{broken`: 500, `{}`: 500, `"text"`: 500} {
		if _, err := rig.orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: key, Value: stored}); err != nil {
			t.Fatal(err)
		}
		code, first := rig.request(http.MethodGet, path, "")
		if code != want || (want == 500 && !strings.Contains(first, `"error"`)) {
			t.Errorf("GET with %s stored = %d %s, want %d", stored, code, first, want)
		}
		if _, second := rig.request(http.MethodGet, path, ""); second != first {
			t.Errorf("two reads of %s differ: %s and %s", stored, first, second)
		}
		if want != 500 {
			continue
		}
		if code, _ := rig.request(http.MethodPost, path, `{}`); code != 500 {
			t.Errorf("a run with %s stored = %d, want 500", stored, code)
		}
		if row, _ := rig.orch.Queries().GetSetting(context.Background(), key); row.Value != stored {
			t.Errorf("the unreadable plans were replaced by %s", row.Value)
		}
	}
}

func (r *snapshotRig) volumePlan(srv db.Service, body string) VolumeBackupConfigResponse {
	r.t.Helper()
	code, out := r.request(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/configs", body)
	var cfg VolumeBackupConfigResponse
	if code != http.StatusCreated || json.Unmarshal([]byte(out), &cfg) != nil {
		r.t.Fatalf("create plan = %d %s", code, out)
	}
	return cfg
}

func TestClearingTheDestinationOfAVolumePlanMeansLocal(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.withS3()
	srv := rig.service("")
	cfg := rig.volumePlan(srv, `{"volumeSource":"data","destinationBucketId":"main","prefix":"mine"}`)
	path := "/api/v1/services/" + srv.ID + "/volume-backups/configs/" + cfg.ID
	if _, body := rig.request(http.MethodPut, path, `{"enabled":true}`); !strings.Contains(body, `"destinationBucketId":"main","prefix":"mine"`) {
		t.Fatalf("an update without a destination changed it: %s", body)
	}
	if _, body := rig.request(http.MethodPut, path, `{"destinationBucketId":"","prefix":""}`); !strings.Contains(body, `"destinationBucketId":"","prefix":""`) {
		t.Fatalf("the destination was not cleared: %s", body)
	}
	uploaded := false
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		uploaded = uploaded || strings.Contains(task.GetContainerAction().GetAction(), `"presignedPutUrl":"http`)
		return actionResult(true, `{"sizeBytes":1,"storageSource":"local"}`)
	})
	code, body := rig.request(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/trigger", `{"configId":"`+cfg.ID+`"}`)
	if code != http.StatusCreated || uploaded || !strings.Contains(body, `"storageSource":"local"`) {
		t.Fatalf("backup = %d %s, sent to a bucket: %v", code, body, uploaded)
	}
}

func TestVolumeBackupOutlivesTheRequestAndNeverOverlaps(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	cfg := rig.volumePlan(srv, `{"volumeSource":"data"}`)
	old := volumeBackupWait
	volumeBackupWait = 50 * time.Millisecond
	t.Cleanup(func() { volumeBackupWait = old })
	release := make(chan struct{})
	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult {
		<-release
		return actionResult(true, `{"sizeBytes":7,"storageSource":"local"}`)
	})
	path := "/api/v1/services/" + srv.ID + "/volume-backups"
	code, body := rig.request(http.MethodPost, path+"/trigger", `{"configId":"`+cfg.ID+`"}`)
	if code != http.StatusAccepted || !strings.Contains(body, `"status":"running"`) {
		t.Fatalf("long backup = %d %s, want 202", code, body)
	}
	if code, body := rig.request(http.MethodPost, path+"/trigger", `{"configId":"`+cfg.ID+`"}`); code != http.StatusConflict {
		t.Fatalf("second backup = %d %s, want 409", code, body)
	}
	close(release)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, body := rig.request(http.MethodGet, path, ""); strings.Contains(body, `"status":"completed"`) && strings.Contains(body, `"sizeBytes":7`) {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the backup was not recorded: %s", body)
		}
	}
}

func TestVolumeBackupFailsWhenTheNodeDisconnects(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult {
		rig.orch.UnregisterAgentSession("node-b")
		return nil
	})
	code, body := rig.request(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/trigger", `{"volumeSource":"data"}`)
	if code != http.StatusBadGateway || !strings.Contains(body, "disconnected") || !strings.Contains(body, `"status":"failed"`) {
		t.Fatalf("backup = %d %s", code, body)
	}
}

func TestMissedVolumeBackupsRunOnceTheNodeIsBack(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	plan := func(source, cron, last string) string {
		cfg := rig.volumePlan(srv, `{"enabled":true,"volumeSource":"`+source+`","cronSchedule":"`+cron+`"}`)
		if _, err := rig.orch.DB().Exec("UPDATE service_volume_backup_configs SET last_backup_at = ?, updated_at = ? WHERE id = ?", last, "2026-12-01 00:00:00", cfg.ID); err != nil {
			t.Fatal(err)
		}
		return cfg.ID
	}
	due := plan("due", "0 3 * * *", "2026-12-19T03:00:20Z")
	plan("done", "0 3 * * *", "2026-12-20T03:00:20Z")
	plan("later", "0 10 * * *", "2026-12-19T10:00:20Z")
	never := plan("never", "0 3 * * 0", "")

	missed := missedVolumeBackups(ctx, rig.orch, now)
	if len(missed) != 2 || !missed[due] || !missed[never] {
		t.Fatalf("missed = %v, want %s and %s", missed, due, never)
	}
	checkAndRunScheduledVolumeBackups(ctx, rig.orch, now, missed)
	if len(missed) != 2 {
		t.Fatal("a missed backup was given up while the node was offline")
	}
	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult {
		return actionResult(true, `{"storageSource":"local"}`)
	})
	checkAndRunScheduledVolumeBackups(ctx, rig.orch, now, missed)
	var completed int
	for deadline := time.Now().Add(5 * time.Second); completed < 2; time.Sleep(10 * time.Millisecond) {
		if err := rig.orch.DB().QueryRow("SELECT COUNT(*) FROM service_volume_backups WHERE status = 'completed'").Scan(&completed); err != nil || time.Now().After(deadline) {
			t.Fatalf("completed %d, %v", completed, err)
		}
	}
	if len(missed) != 0 {
		t.Errorf("missed = %v after they ran", missed)
	}
}

// #686: a plan due while its node was offline failed and waited for its next regular time.
func TestAVolumeBackupThatIsDueWaitsForItsNode(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	ctx := context.Background()
	rig.volumePlan(srv, `{"enabled":true,"volumeSource":"data","cronSchedule":"0 3 * * *"}`)
	due := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	missed := map[string]bool{}
	count := func(status string) string {
		return rig.text(`SELECT COUNT(*) FROM service_volume_backups WHERE status LIKE '` + status + `'`)
	}

	for _, at := range []time.Duration{0, time.Minute, 24 * time.Hour} { // it misses two regular times
		checkAndRunScheduledVolumeBackups(ctx, rig.orch, due.Add(at), missed)
	}
	time.Sleep(100 * time.Millisecond)
	if n, last := count("%"), rig.text(`SELECT last_backup_status FROM service_volume_backup_configs`); n != "0" || last != "idle" {
		t.Fatalf("%s backups and the plan is %q while the node is offline, want none and idle", n, last)
	}

	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult {
		return actionResult(true, `{"storageSource":"local"}`)
	})
	for i := range 3 {
		checkAndRunScheduledVolumeBackups(ctx, rig.orch, due.Add(25*time.Hour+time.Duration(i)*time.Minute), missed)
		for deadline := time.Now().Add(5 * time.Second); count("completed") != "1"; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the backup did not run when the node was back")
			}
		}
	}
	time.Sleep(100 * time.Millisecond)
	if n := count("%"); n != "1" {
		t.Errorf("%s backups after the node was back, want 1", n)
	}
}

func TestInterruptedVolumeBackupDoesNotBlockTheNext(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	if _, err := rig.orch.DB().Exec("INSERT INTO service_volume_backups (id, service_id, config_id, volume_source, volume_target, volume_type, filename, status) VALUES ('old', ?, '', 'data', '/data', 'volume', 'f', 'running')", srv.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	StartVolumeBackupScheduler(ctx, rig.orch, time.Hour)
	if b, err := loadVolumeBackupByID(ctx, rig.orch, "old", srv.ID); err != nil || b.Status != "failed" || b.ErrorMessage == "" {
		t.Fatalf("interrupted backup = %+v, %v", b, err)
	}
}

// #706
func TestBackupOfADatabaseSetUpAsInTheDocs(t *testing.T) {
	for _, c := range []struct {
		name, image, want string
		env               map[string]string
	}{
		{"MariaDB", "mariadb:11", `"$d" --no-tablespaces $g -u 'shop' -p'user pass' 'shop'`,
			map[string]string{"MARIADB_ROOT_PASSWORD": "root pass", "MARIADB_DATABASE": "shop", "MARIADB_USER": "shop", "MARIADB_PASSWORD": "user pass"}},
		{"MariaDB with root only", "mariadb:11", `-u 'root' -p'root pass' 'shop'`,
			map[string]string{"MARIADB_ROOT_PASSWORD": "root pass", "MARIADB_DATABASE": "shop"}},
		{"MariaDB in a stack", "", `-u 'root' -p'root pass' --all-databases`, map[string]string{"MARIADB_ROOT_PASSWORD": "root pass"}},
		{"Valkey without a password", "valkey/valkey:8-alpine", "redis-cli --rdb", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			rig := newSnapshotRig(t)
			srv := rig.service("")
			rig.exec("UPDATE services SET image = ? WHERE id = ?", c.image, srv.ID)
			for k, v := range c.env {
				rig.exec("INSERT INTO service_env_vars (id, service_id, key, value) VALUES (?1, ?2, ?1, ?3)", k, srv.ID, v)
			}
			commands := make(chan string, 1)
			rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
				commands <- task.GetExec().GetCommand()
				return dumpResult("-- dump")
			})
			code, body := rig.request(http.MethodPost, "/api/v1/services/"+srv.ID+"/backup", `{}`)
			if code != http.StatusOK || !strings.Contains(body, `"hasDbDump":true`) {
				t.Fatalf("backup = %d %s", code, body)
			}
			if got := <-commands; !strings.Contains(got, c.want) {
				t.Errorf("the dump does not use the variables of the service: %s", got)
			}
		})
	}
}

func TestRestoreOfMariaDBUsesItsRootPassword(t *testing.T) {
	env := []db.ServiceEnvVar{{Key: "MARIADB_ROOT_PASSWORD", Value: "root pass"}, {Key: "MARIADB_PASSWORD", Value: "user pass"}}
	if got := restoreScript("/tmp/f", "mariadb", "shop", "shop", env); !strings.Contains(got, "MYSQL_PWD='root pass'") || !strings.Contains(got, "-u 'root'") {
		t.Errorf("restore script: %s", got)
	}
}
