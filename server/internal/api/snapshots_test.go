package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

// fakeS3 is a bucket named "b" that lists two objects per page.
type fakeS3 struct {
	mu           sync.Mutex
	objects      map[string]string
	refuseDelete bool
	refuseList   bool
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := strings.TrimPrefix(r.URL.Path, "/b/")
	switch {
	case r.URL.Path == "/b":
		if f.refuseList {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "<?xml version=\"1.0\"?>\n<Error><Code>AccessDenied</Code></Error>")
			return
		}
		var names []string
		for n := range f.objects {
			if strings.HasPrefix(n, r.URL.Query().Get("prefix")) && n > r.URL.Query().Get("continuation-token") {
				names = append(names, n)
			}
		}
		slices.Sort(names)
		fmt.Fprint(w, "<ListBucketResult>")
		if len(names) > 2 {
			names = names[:2]
			fmt.Fprintf(w, "<IsTruncated>true</IsTruncated><NextContinuationToken>%s</NextContinuationToken>", names[1])
		}
		for _, n := range names {
			fmt.Fprintf(w, "<Contents><Key>%s</Key><LastModified>2020-01-01T00:00:00Z</LastModified><Size>%d</Size></Contents>", n, len(f.objects[n]))
		}
		fmt.Fprint(w, "</ListBucketResult>")
	case r.Method == http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		f.objects[name] = string(b)
	case r.Method == http.MethodDelete:
		if f.refuseDelete {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		delete(f.objects, name)
		w.WriteHeader(http.StatusNoContent)
	default:
		body, ok := f.objects[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, body)
	}
}

type snapshotRig struct {
	t      *testing.T
	orch   *orchestrator.Orchestrator
	router http.Handler
	dir    string
	s3     *fakeS3
}

func newSnapshotRig(t *testing.T) *snapshotRig {
	dir := t.TempDir()
	t.Setenv("TAKO_BACKUP_DIR", dir)
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "tako.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "secret")
	return &snapshotRig{t: t, orch: orch, router: newTestRouter(t, database, orch), dir: dir}
}

func (r *snapshotRig) set(key string, value any) {
	r.t.Helper()
	b, _ := json.Marshal(value)
	if _, err := r.orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: key, Value: string(b)}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *snapshotRig) withS3() {
	r.s3 = &fakeS3{objects: map[string]string{}}
	srv := httptest.NewServer(r.s3)
	r.t.Cleanup(srv.Close)
	r.set("s3_buckets", []map[string]any{{"id": "main", "endpoint": srv.URL, "bucket": "b", "accessKeyId": "k", "secretAccessKey": "s", "isDefault": true}})
}

// add records a snapshot of the given age and writes its copies.
func (r *snapshotRig) add(days int, change func(*ClusterBackupSnapshot)) ClusterBackupSnapshot {
	at := time.Now().UTC().AddDate(0, 0, -days)
	s := ClusterBackupSnapshot{
		ID: fmt.Sprintf("snap-%d", days), Filename: snapshotFilePrefix + at.Format("2006-01-02-150405") + ".tar.gz",
		Status: "completed", CreatedAt: at.Format(time.RFC3339),
	}
	if change != nil {
		change(&s)
	}
	if err := os.WriteFile(filepath.Join(r.dir, s.Filename), []byte("local"), 0o600); err != nil {
		r.t.Fatal(err)
	}
	if r.s3 != nil {
		s.S3BucketID = "main"
		r.s3.objects[s.Filename] = "remote"
	}
	updateSnapshotCatalog(context.Background(), r.orch, func(l []ClusterBackupSnapshot) []ClusterBackupSnapshot { return append(l, s) })
	return s
}

func (r *snapshotRig) call(method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r.router.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/backups"+path, strings.NewReader(body)))
	return rec
}

func (r *snapshotRig) ids() []string {
	var ids []string
	for _, s := range listStoredSnapshots(context.Background(), r.orch) {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	return ids
}

func (r *snapshotRig) hasLocal(s ClusterBackupSnapshot) bool {
	_, err := os.Stat(filepath.Join(r.dir, s.Filename))
	return err == nil
}

func TestDeleteSnapshotRemovesEveryCopy(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.withS3()
	newest, old := rig.add(1, nil), rig.add(2, nil)

	if rec := rig.call("DELETE", "/snapshots/"+newest.ID, ""); rec.Code != http.StatusConflict {
		t.Fatalf("deleting the newest = %d, want 409", rec.Code)
	}

	rig.s3.refuseDelete = true
	rec := rig.call("DELETE", "/snapshots/"+old.ID, "")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "the S3 copy could not be deleted") {
		t.Fatalf("partial failure = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "local copy") || !slices.Contains(rig.ids(), old.ID) {
		t.Fatalf("the entry must stay while a copy is left: %s, %v", rec.Body, rig.ids())
	}

	rig.s3.refuseDelete = false
	if rec := rig.call("DELETE", "/snapshots/"+old.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if _, left := rig.s3.objects[old.Filename]; left || rig.hasLocal(old) || slices.Contains(rig.ids(), old.ID) {
		t.Fatal("a copy or the entry is left")
	}
	if rec := rig.call("DELETE", "/snapshots/"+old.ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", rec.Code)
	}
}

func TestSnapshotOfRunningUpdateIsLocked(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.add(1, nil)
	old := rig.add(40, nil)
	data := t.TempDir()
	t.Setenv("TAKO_DB_PATH", filepath.Join(data, "tako.db"))
	run := func(state string) {
		b, _ := json.Marshal(OTARun{State: state, SnapshotID: old.ID})
		if err := os.WriteFile(filepath.Join(data, "ota-run.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run("running")
	if rec := rig.call("DELETE", "/snapshots/"+old.ID, ""); rec.Code != http.StatusConflict {
		t.Fatalf("delete during the update = %d, want 409", rec.Code)
	}
	run("succeeded")
	if rec := rig.call("DELETE", "/snapshots/"+old.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete after the update = %d, want 204", rec.Code)
	}
}

func TestDownloadSnapshot(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.withS3()
	s := rig.add(1, nil)
	path := "/snapshots/" + s.ID + "/download"

	rec := rig.call("GET", path, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "local" || !strings.Contains(rec.Header().Get("Content-Disposition"), s.Filename) {
		t.Fatalf("local download = %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	if err := os.Remove(filepath.Join(rig.dir, s.Filename)); err != nil {
		t.Fatal(err)
	}
	if rec := rig.call("GET", path, ""); rec.Code != http.StatusOK || rec.Body.String() != "remote" {
		t.Fatalf("download from S3 = %d %q", rec.Code, rec.Body)
	}
}

func TestSnapshotRoutesNeedAdmin(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.add(1, nil)
	s := rig.add(2, nil)
	for method, path := range map[string]string{"DELETE": "", "PATCH": "", "GET": "/download"} {
		rec := httptest.NewRecorder()
		NewRouter(rig.orch.DB(), rig.orch).ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/backups/snapshots/"+s.ID+path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session = %d, want 401", method, rec.Code)
		}
	}
}

func TestPruneSnapshots(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.withS3()
	// No schedule is configured, so the default of 30 days applies.
	for _, d := range []int{35, 36, 37} {
		rig.add(d, nil) // the three newest, all past the retention
	}
	pinned := rig.add(50, nil)
	if rec := rig.call("PATCH", "/snapshots/"+pinned.ID, `{"pinned":true}`); rec.Code != http.StatusOK {
		t.Fatalf("pin = %d %s", rec.Code, rec.Body)
	}
	expired := rig.add(60, nil)
	foreign := snapshotFilePrefix + "2020-01-01-000000.tar.gz"
	rig.s3.objects[foreign] = "another cluster"

	rig.s3.refuseList = true
	pruneSnapshots(context.Background(), rig.orch, time.Now())
	if !slices.Contains(rig.ids(), expired.ID) {
		t.Fatal("pruned without knowing what is in the bucket")
	}

	rig.s3.refuseList = false
	pruneSnapshots(context.Background(), rig.orch, time.Now())
	if want := []string{"snap-35", "snap-36", "snap-37", "snap-50"}; !slices.Equal(rig.ids(), want) {
		t.Fatalf("left %v, want %v", rig.ids(), want)
	}
	if _, left := rig.s3.objects[expired.Filename]; left || rig.hasLocal(expired) {
		t.Fatal("a copy of the expired snapshot is left")
	}
	if _, ok := rig.s3.objects[foreign]; !ok {
		t.Fatal("deleted an archive this server has no record of")
	}
}

func TestPruneAdoptsForgottenArchives(t *testing.T) {
	rig := newSnapshotRig(t)
	for _, d := range []int{1, 2, 3} {
		rig.add(d, nil)
	}
	write := func(days int) ClusterBackupSnapshot {
		s := ClusterBackupSnapshot{Filename: snapshotFilePrefix + time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02-150405") + ".tar.gz"}
		if err := os.WriteFile(filepath.Join(rig.dir, s.Filename), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return s
	}
	recent, expired, writing := write(10), write(90), write(0)
	pruneSnapshots(context.Background(), rig.orch, time.Now())
	if !rig.hasLocal(recent) || len(rig.ids()) != 4 {
		t.Fatalf("a forgotten archive within the retention should be listed: %v", rig.ids())
	}
	if rig.hasLocal(expired) {
		t.Fatal("a forgotten archive past the retention is left on disk")
	}
	if !rig.hasLocal(writing) {
		t.Fatal("removed an archive that may still be being written")
	}
}

func TestSnapshotRecordsOriginAndLocation(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.withS3()
	if _, err := ExecuteLabeledSnapshot(context.Background(), rig.orch, "before updating"); err != nil {
		t.Fatal(err)
	}
	var list []ClusterBackupSnapshot
	if err := json.Unmarshal(rig.call("GET", "/snapshots", "").Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}
	if s := list[0]; s.Origin != snapshotPreUpdate || !slices.Equal(s.Locations, []string{"local", "s3"}) || s.Locked == "" {
		t.Fatalf("snapshot = %+v", s)
	}
}

func TestRestoreKeepsTheCurrentCatalog(t *testing.T) {
	rig := newSnapshotRig(t)
	ctx := context.Background()
	first, err := ExecuteSnapshot(ctx, rig.orch)
	if err != nil {
		t.Fatal(err)
	}
	later := rig.add(0, func(s *ClusterBackupSnapshot) {
		s.ID, s.Filename = "later", snapshotFilePrefix+"2026-01-01-000000.tar.gz"
	})
	if _, err := ExecuteRestore(ctx, rig.orch, first.ID); err != nil {
		t.Fatal(err)
	}
	if ids := rig.ids(); !slices.Contains(ids, later.ID) || !slices.Contains(ids, first.ID) {
		t.Fatalf("after the restore = %v", ids)
	}
}
