package api

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// dumpResult is what the dump script prints for a dump.
func dumpResult(dump string) *takov1.AgentTaskResult {
	return execResult(fmt.Sprintf("%d\n%s\n", len(dump), base64.StdEncoding.EncodeToString([]byte(dump))), 0)
}

func (r *snapshotRig) savePlans(serviceID string, plans ...ServiceBackupConfig) {
	r.t.Helper()
	// Like the API: a run that is just ending still writes its result into the stored plans.
	servicePlansMu.Lock()
	defer servicePlansMu.Unlock()
	r.set("service_backup_"+serviceID, plans)
}

func (r *snapshotRig) plans(serviceID string) []ServiceBackupConfig {
	r.t.Helper()
	plans, err := loadServiceBackupConfigs(context.Background(), r.orch, serviceID)
	if err != nil {
		r.t.Fatal(err)
	}
	return plans
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
	}
}

func databasePlan(id, cron string) ServiceBackupConfig {
	return ServiceBackupConfig{ID: id, Name: id, Enabled: true, CronSchedule: cron, TargetContainer: "tako-app-store",
		DatabaseType: "auto", RetentionDays: 7, UpdatedAt: "2026-12-01T00:00:00Z"}
}

func (r *snapshotRig) runs(status string) (n int) {
	r.t.Helper()
	if err := r.orch.DB().QueryRow("SELECT COUNT(*) FROM service_backups WHERE status = ?", status).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// #382: nothing ran the plans. Only the scheduler is started here, no trigger is called.
func TestDatabaseBackupPlanRunsOnItsSchedule(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("postgresql") // how Tako stores a Postgres service
	due, off := databasePlan("due", "* * * * *"), databasePlan("off", "* * * * *")
	due.UpdatedAt = time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	off.Enabled = false
	rig.savePlans(srv.ID, due, off)
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		if !strings.Contains(task.GetExec().GetCommand(), "pg_dump") {
			return execResult("unexpected command", 1)
		}
		return dumpResult("-- the dump")
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	StartServiceBackupScheduler(ctx, rig.orch, 5*time.Millisecond)

	eventually(t, "the plan did not run", func() bool { return rig.plans(srv.ID)[0].LastBackupAt != "" })
	plans := rig.plans(srv.ID)
	if plans[0].LastBackupStatus != "local_only" || plans[1].LastBackupAt != "" {
		t.Fatalf("plans = %+v", plans)
	}
	files, _ := filepath.Glob(filepath.Join(rig.dir, "service-store-*.tar.gz"))
	if len(files) == 0 {
		t.Fatal("a backup was recorded without an archive")
	}
	if dump := readArchiveEntry(t, files[0], "database_dump.sql"); dump != "-- the dump" {
		t.Fatalf("dump in the archive = %q", dump)
	}
}

func TestDatabaseBackupScheduleTimes(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("postgres")
	var dumps atomic.Int32
	answer := func(*takov1.MasterTask) *takov1.AgentTaskResult { dumps.Add(1); return dumpResult("x") }
	rig.savePlans(srv.ID, databasePlan("daily", "0 2 * * *"))
	s := &serviceBackupScheduler{orch: rig.orch, due: map[[2]string]bool{}}
	at := func(clock string) {
		t.Helper()
		now, err := time.Parse(time.RFC3339, clock)
		if err != nil {
			t.Fatal(err)
		}
		s.run(context.Background(), now)
	}
	expect := func(want int, why string) {
		t.Helper()
		eventually(t, why, func() bool { return rig.runs("running") == 0 && rig.runs("completed") >= want })
		if got := rig.runs("completed"); got != want || int(dumps.Load()) != want {
			t.Fatalf("%s: %d backups, want %d", why, got, want)
		}
	}

	rig.savePlans(srv.ID, func() ServiceBackupConfig {
		p := databasePlan("daily", "0 2 * * *")
		p.UpdatedAt = "2099-12-20T12:00:00Z"
		return p
	}())
	at("2099-12-20T23:00:00Z")
	expect(0, "not due yet")
	at("2099-12-21T02:00:30Z")
	expect(0, "the node is offline")
	rig.agent(answer)
	at("2099-12-21T02:20:30Z")
	expect(1, "due while the node was offline")
	at("2099-12-21T02:21:30Z")
	expect(1, "already done")
	at("2099-12-22T01:59:59Z")
	at("2099-12-22T02:01:01Z") // the ticker skipped the whole minute the plan was due in
	expect(2, "a late tick")

	// Saved by a version that never ran it: the schedule starts now and does not catch up on years.
	old := databasePlan("old", "* * * * *")
	old.UpdatedAt = ""
	rig.savePlans(srv.ID, old)
	at("2099-12-23T10:00:00Z")
	if got := rig.plans(srv.ID)[0].UpdatedAt; got != "2099-12-23T10:00:00Z" {
		t.Fatalf("the schedule of an old plan starts at %q", got)
	}
	expect(2, "an old plan ran at once")
	at("2099-12-23T10:01:00Z")
	expect(3, "an old plan on its schedule")
}

// #382: a run may not count as a backup when the database is not in it.
func TestDatabaseBackupWithoutADumpFails(t *testing.T) {
	for name, c := range map[string]struct {
		serviceType, planType string
		reply                 *takov1.AgentTaskResult
		want                  string
	}{
		"nothing detected": {"", "auto", dumpResult("x"), "no database was recognised"},
		"unknown type":     {"oracle", "auto", dumpResult("x"), `"oracle"`},
		"dump fails":       {"postgresql", "auto", execResult("pg_dump: error: database \"nope\" does not exist\n", 1), "does not exist"},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newSnapshotRig(t)
			srv := rig.service(c.serviceType)
			rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult { return c.reply })
			plan := databasePlan("p", "0 2 * * *")
			plan.DatabaseType = c.planType
			rig.savePlans(srv.ID, plan)
			code, body := rig.request(http.MethodPost, "/api/v1/services/"+srv.ID+"/backup", `{"backupId":"p"}`)
			if code != http.StatusBadGateway || !strings.Contains(strings.ReplaceAll(body, `\"`, `"`), c.want) {
				t.Errorf("backup = %d %s", code, body)
			}
			if p := rig.plans(srv.ID)[0]; p.LastBackupStatus != "failed" {
				t.Errorf("recorded as %q", p.LastBackupStatus)
			}
			if files, _ := filepath.Glob(filepath.Join(rig.dir, "service-*")); len(files) != 0 {
				t.Errorf("left %v", files)
			}
		})
	}
}

func TestDatabaseBackupRetention(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("postgres")
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	add := func(plan, name, status string, days int) string {
		t.Helper()
		path := filepath.Join(rig.dir, name+".tar.gz")
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := rig.orch.DB().Exec("INSERT INTO service_backups (id, service_id, plan_id, filename, status, started_at) VALUES (?1, ?2, ?3, ?1 || '.tar.gz', ?4, ?5)",
			name, srv.ID, plan, status, now.AddDate(0, 0, -days).Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	plan := databasePlan("p", "0 2 * * *") // seven days
	gone := []string{add("p", "old", "completed", 30), add("p", "past", "completed", 8)}
	kept := []string{add("p", "recent", "completed", 6), add("other", "other", "completed", 30), add("", "manual", "completed", 30)}
	stray := filepath.Join(rig.dir, "service-store-20200101-000000.tar.gz") // from before runs were recorded
	if err := os.WriteFile(stray, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	pruneServiceBackups(context.Background(), rig.orch, srv.ID, plan, now)
	for _, path := range gone {
		if exists(path) {
			t.Errorf("%s is past the retention and still there", path)
		}
	}
	for _, path := range append(kept, stray) {
		if !exists(path) {
			t.Errorf("%s was deleted", path)
		}
	}
	// The plan fails from here on. Its last good backup stays, however old it gets.
	add("p", "failed", "failed", -20)
	pruneServiceBackups(context.Background(), rig.orch, srv.ID, plan, now.AddDate(1, 0, 0))
	if !exists(kept[0]) {
		t.Error("the last good backup was deleted")
	}
	if n := rig.runs("failed"); n != 0 {
		t.Errorf("%d old failures are left", n)
	}

	// A copy that cannot be deleted keeps its record.
	add("p", "newest", "completed", 0)
	if _, err := rig.orch.DB().Exec("UPDATE service_backups SET s3_bucket_id = 'gone' WHERE id = 'recent'"); err != nil {
		t.Fatal(err)
	}
	before := rig.runs("completed")
	pruneServiceBackups(context.Background(), rig.orch, srv.ID, plan, now.AddDate(0, 0, 30))
	if rig.runs("completed") != before {
		t.Error("the record of a copy that still exists in S3 was dropped")
	}
}

func TestDatabaseBackupAlerts(t *testing.T) {
	rig := newAlertRig(t)
	srv := rig.snapshotRig.service("postgres")
	rig.exec(`UPDATE services SET status = 'stopped'`)
	rig.exec(`DELETE FROM nodes WHERE id NOT IN ('n1', 'node-b')`)
	var fail atomic.Bool
	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult {
		if fail.Load() {
			return execResult("no such database", 1)
		}
		return dumpResult("x")
	})
	plan := databasePlan("p", "0 2 * * *")
	plan.UpdatedAt = rig.now.Format(time.RFC3339)
	rig.savePlans(srv.ID, plan)
	backup := func() {
		_, _ = runServiceBackup(context.Background(), rig.orch, srv, plan, plan.ID)
	}
	rig.expect(rig.run(2)) // new, nothing is late

	fail.Store(true)
	backup()
	rig.expect(rig.run(1), "The database backup of service store failed")
	if h, err := databaseBackupHealth(context.Background(), rig.orch, rig.now); err != nil || len(h) != 1 || h[0].State != backupFailed || !strings.Contains(h[0].Error, "no such database") {
		t.Fatalf("health = %+v, %v", h, err)
	}
	if _, body := rig.snapshotRig.request(http.MethodGet, "/api/v1/backups/status", ""); !strings.Contains(body, `"serviceName":"store"`) || !strings.Contains(body, `"state":"failed"`) {
		t.Fatalf("status = %s", body)
	}
	fail.Store(false)
	backup()
	rig.expect(rig.run(1), "The database backup of service store works again")

	rig.now = rig.now.Add(26 * time.Hour)
	rig.expect(rig.run(1), "The database backup of service store is overdue")
	// #371: turning the plan off or deleting it is no recovery.
	rig.exec(`UPDATE service_backups SET completed_at = ?`, rig.now.Add(-26*time.Hour).Format(time.RFC3339))
	if code, body := rig.snapshotRig.request(http.MethodPut, "/api/v1/services/"+srv.ID+"/backup", `[]`); code != http.StatusOK {
		t.Fatalf("delete plan = %d %s", code, body)
	}
	rig.expect(rig.run(3))
}

func TestDatabaseBackupUploadFailureIsAnAlert(t *testing.T) {
	rig := newAlertRig(t)
	srv := rig.snapshotRig.service("postgres")
	rig.exec(`UPDATE services SET status = 'stopped'`)
	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult { return dumpResult("x") })
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer refuse.Close()
	rig.set("s3_buckets", []S3BucketConfig{{ID: "main", Endpoint: refuse.URL, Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s"}})
	plan := databasePlan("p", "0 2 * * *")
	plan.UpdatedAt = rig.now.Format(time.RFC3339)
	rig.savePlans(srv.ID, plan)
	if _, err := runServiceBackup(context.Background(), rig.orch, srv, plan, plan.ID); err != nil {
		t.Fatal(err)
	}
	rig.expect(rig.run(1), "The database backup of service store failed")
	if got := rig.plans(srv.ID)[0].LastBackupStatus; got != "local_only" {
		t.Fatalf("status = %q", got)
	}
}

func TestSavingBackupPlansKeepsWhatTheServerKnows(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("postgres")
	plan := databasePlan("p", "0 2 * * *")
	plan.LastBackupAt, plan.LastBackupStatus = "2026-12-20T02:00:00Z", "completed"
	rig.savePlans(srv.ID, plan)
	put := func(body string) (int, ServiceBackupConfig) {
		t.Helper()
		code, out := rig.request(http.MethodPut, "/api/v1/services/"+srv.ID+"/backup", body)
		var saved []ServiceBackupConfig
		_ = json.Unmarshal([]byte(out), &saved)
		if len(saved) == 0 {
			return code, ServiceBackupConfig{}
		}
		return code, saved[0]
	}
	// A page that was loaded earlier sends what it knew then.
	if _, p := put(`[{"id":"p","name":"new","enabled":true,"cronSchedule":"0 2 * * *","lastBackupAt":"2020-01-01T00:00:00Z","lastBackupStatus":"failed"}]`); p.LastBackupAt != plan.LastBackupAt || p.LastBackupStatus != "completed" || p.UpdatedAt != plan.UpdatedAt {
		t.Errorf("after a rename: %+v", p)
	}
	if _, p := put(`[{"id":"p","enabled":true,"cronSchedule":"0 3 * * *"}]`); p.UpdatedAt == plan.UpdatedAt || p.LastBackupAt != plan.LastBackupAt {
		t.Errorf("after a new schedule: %+v", p)
	}
	for _, bad := range []string{`[{"id":"p","cronSchedule":"never"}]`, `[{"id":"p"},{"id":"p"}]`} {
		if code, _ := put(bad); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", bad, code)
		}
	}
	if got := rig.plans(srv.ID)[0].CronSchedule; got != "0 3 * * *" {
		t.Errorf("a refused save changed the plan: %s", got)
	}
}

func TestInterruptedDatabaseBackupIsAFailure(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("postgres")
	rig.savePlans(srv.ID, databasePlan("p", "0 2 * * *"))
	if _, err := rig.orch.DB().Exec("INSERT INTO service_backups (id, service_id, plan_id, filename, started_at) VALUES ('r', ?, 'p', 'f.tar.gz', '2026-12-20T02:00:00Z')", srv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := runServiceBackup(context.Background(), rig.orch, srv, databasePlan("p", ""), "p"); !errors.Is(err, errServiceBackupRunning) {
		t.Fatalf("a second run next to an open one: %v", err)
	}
	failInterruptedServiceBackups(context.Background(), rig.orch)
	if p := rig.plans(srv.ID)[0]; p.LastBackupStatus != "failed" || rig.runs("running") != 0 {
		t.Fatalf("plan = %+v", p)
	}
}

// A backup taken with other settings says nothing about the plan.
func TestOverriddenBackupDoesNotCountForThePlan(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("postgres")
	rig.savePlans(srv.ID, databasePlan("p", "0 2 * * *"))
	if code, body := rig.request(http.MethodPost, "/api/v1/services/"+srv.ID+"/backup", `{"backupId":"p","databaseType":"none"}`); code != http.StatusOK {
		t.Fatalf("backup = %d %s", code, body)
	}
	if p := rig.plans(srv.ID)[0]; p.LastBackupAt != "" || p.DatabaseType != "auto" {
		t.Fatalf("plan = %+v", p)
	}
}

func readArchiveEntry(t *testing.T, path, name string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			t.Fatalf("%s is not in %s: %v", name, path, err)
		}
		if h.Name == name {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
	}
}

// #423: a mistyped or deleted plan backed up the first one, and changed its last backup and retention.
func TestAnUnknownBackupPlanRunsNothing(t *testing.T) {
	rig, id, _, done := liveService(t)
	rig.set("service_backup_"+id, []ServiceBackupConfig{databasePlan("nightly", "0 3 * * *"), databasePlan("weekly", "0 3 * * 0")})
	before := rig.plans(id)
	path := "/api/v1/services/" + id + "/backup"
	for body, want := range map[string]int{`{"backupId":"nightly-old"}`: http.StatusNotFound, `{"backupId":`: http.StatusBadRequest} {
		if code, answer := rig.request(http.MethodPost, path, body); code != want {
			t.Errorf("%s = %d %s, want %d", body, code, answer, want)
		}
	}
	time.Sleep(50 * time.Millisecond)
	var rows int
	if err := rig.orch.DB().QueryRow("SELECT COUNT(*) FROM service_backups").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || done() != "" || !reflect.DeepEqual(rig.plans(id), before) {
		t.Errorf("something ran: %d backups, agent got %q, plans %+v", rows, done(), rig.plans(id))
	}
	// Without an ID the first plan runs, and a known ID runs its own. This agent has no database, so
	// both reach it and fail there.
	for body, plan := range map[string]int{"": 0, `{"backupId":"weekly"}`: 1} {
		if code, answer := rig.request(http.MethodPost, path, body); code != http.StatusBadGateway {
			t.Errorf("%q = %d %s", body, code, answer)
		}
		if got := rig.plans(id)[plan].LastBackupStatus; got != "failed" {
			t.Errorf("%q: plan %d has status %q", body, plan, got)
		}
	}
}

// #727: the prefix of a plan was stored and never used.
func TestDatabaseBackupUsesThePrefixOfItsPlan(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("postgres")
	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult { return dumpResult("x") })
	var mu sync.Mutex
	objects := map[string][]byte{}
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			objects[r.URL.Path], _ = io.ReadAll(r.Body)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			body, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
			}
			_, _ = w.Write(body)
		}
	}))
	defer s3.Close()
	rig.set("s3_buckets", []S3BucketConfig{{ID: "main", Endpoint: s3.URL, Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s"}})
	has := func(key string) bool {
		mu.Lock()
		defer mu.Unlock()
		_, ok := objects[key]
		return ok
	}
	ctx := context.Background()
	// The last one is from before the key was recorded: it is at the root.
	for prefix, folder := range map[string]string{"/rc1/pg/": "/b/rc1/pg/", "": "/b/services/store/backups/", "../up": "/b/services/store/backups/", "root": "/b/"} {
		plan := databasePlan("p", "0 2 * * *")
		plan.DestinationBucketID, plan.Prefix = "main", prefix
		rig.savePlans(srv.ID, plan)
		res, err := runServiceBackup(ctx, rig.orch, srv, plan, plan.ID)
		if err != nil || res.CopyError != nil {
			t.Fatal(err, res.CopyError)
		}
		if prefix == "root" {
			mu.Lock()
			objects["/b/"+res.Filename] = objects["/b/root/"+res.Filename]
			delete(objects, "/b/root/"+res.Filename)
			mu.Unlock()
			if _, err := rig.orch.DB().Exec("UPDATE service_backups SET s3_key = ''"); err != nil {
				t.Fatal(err)
			}
		}
		if !has(folder + res.Filename) {
			t.Errorf("prefix %q: the archive is not in %s: %v", prefix, folder, slices.Collect(maps.Keys(objects)))
			continue
		}
		if err := os.Remove(filepath.Join(rig.dir, res.Filename)); err != nil {
			t.Fatal(err)
		}
		b, err := scanServiceBackup(rig.orch.DB().QueryRow(serviceBackupColumns+" WHERE filename = ?", res.Filename))
		if err != nil {
			t.Fatal(err)
		}
		archive, err := openServiceBackup(ctx, rig.orch, b)
		if err != nil {
			t.Errorf("prefix %q: a restore does not find the copy: %v", prefix, err)
		} else {
			_ = archive.Close()
		}
		if _, err := rig.orch.DB().Exec("UPDATE service_backups SET status = 'failed', started_at = '2020-01-01T00:00:00Z'"); err != nil {
			t.Fatal(err)
		}
		pruneServiceBackups(ctx, rig.orch, srv.ID, plan, time.Now().UTC())
		if has(folder + res.Filename) {
			t.Errorf("prefix %q: the retention left the copy", prefix)
		}
	}
}
