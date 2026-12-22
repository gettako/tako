package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"gettako.dev/tako/internal/store/db"
)

func TestSnapshotHealth(t *testing.T) {
	daily := map[string]any{"enabled": true, "frequency": "daily"}
	weekly := map[string]any{"enabled": true, "frequency": "weekly"}
	off := map[string]any{"enabled": false, "frequency": "daily"}
	for name, tc := range map[string]struct {
		schedule map[string]any
		ages     []int
		fail     bool
		s3Error  string
		want     string
	}{
		"nothing at all":           {want: backupNone},
		"schedule off":             {schedule: off, ages: []int{1}, want: backupOK},
		"never succeeded":          {schedule: daily, want: backupNever},
		"recent":                   {schedule: daily, ages: []int{1, 9}, want: backupOK},
		"old":                      {schedule: daily, ages: []int{3}, want: backupStale},
		"old without schedule":     {ages: []int{3}, want: backupStale},
		"weekly, six days old":     {schedule: weekly, ages: []int{6}, want: backupOK},
		"weekly, nine days old":    {schedule: weekly, ages: []int{9}, want: backupStale},
		"failed after the last":    {schedule: daily, ages: []int{1}, fail: true, want: backupFailed},
		"failed, schedule now off": {schedule: off, ages: []int{1}, fail: true, want: backupOK},
		"upload failed":            {schedule: daily, ages: []int{1}, s3Error: "403", want: backupCopyFailed},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newSnapshotRig(t)
			if tc.schedule != nil {
				rig.set("backup_schedule", tc.schedule)
			}
			for _, d := range tc.ages {
				rig.add(d, func(s *ClusterBackupSnapshot) { s.S3Error = tc.s3Error })
			}
			if tc.fail {
				recordSnapshotFailure(context.Background(), rig.orch, errors.New("disk full"))
			}
			h := snapshotHealth(context.Background(), rig.orch, time.Now())
			if h.State != tc.want {
				t.Fatalf("state = %q, want %q (%+v)", h.State, tc.want, h)
			}
			if tc.fail && tc.want == backupFailed && h.Error != "disk full" {
				t.Fatalf("error = %q", h.Error)
			}
		})
	}
}

func TestScheduledSnapshotFailureIsRecorded(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.set("backup_schedule", map[string]any{"enabled": true, "frequency": "hourly"})
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	if err := os.Chmod(rig.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rig.dir, 0o700) })
	checkAndRunScheduledBackup(context.Background(), rig.orch)
	if h := snapshotHealth(context.Background(), rig.orch, time.Now()); h.State != backupFailed || h.Error == "" {
		t.Fatalf("health = %+v", h)
	}
}

func TestVolumeBackupHealth(t *testing.T) {
	rig := newSnapshotRig(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := rig.orch.DB().ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rig.orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "p", Name: "P"}); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO nodes (id, name, ip_address, role, status) VALUES ('n', 'n', '10.0.0.1', 'worker', 'online')`)
	service := func(id string) {
		exec(`INSERT INTO services (id, project_id, node_id, name, slug) VALUES (?, 'p', 'n', ?, ?)`, id, id, id)
	}
	plan := func(service, volume, status string) {
		exec(`INSERT INTO service_volume_backup_configs (id, service_id, volume_source, volume_target, enabled, cron_schedule, last_backup_status, created_at)
			VALUES (?, ?, ?, '/d', 1, '0 3 * * *', ?, '2026-12-01 00:00:00')`, service+volume, service, volume, status)
	}
	backup := func(service, volume, status, where, at string) {
		exec(`INSERT INTO service_volume_backups (id, service_id, volume_source, volume_target, filename, status, storage_source, completed_at)
			VALUES (?, ?, ?, '/d', 'f', ?, ?, ?)`, service+volume+at, service, volume, status, where, at)
	}

	for _, id := range []string{"fresh", "missed", "failed", "never", "manual", "two", "unused"} {
		service(id)
	}
	plan("fresh", "v", "completed")
	backup("fresh", "v", "completed", "s3", "2026-12-20T03:00:09Z")
	plan("missed", "v", "completed")
	backup("missed", "v", "completed", "s3", "2026-12-18T03:00:09Z")
	plan("failed", "v", "failed")
	backup("failed", "v", "completed", "s3", "2026-12-19T03:00:09Z")
	backup("failed", "v", "failed", "s3", "2026-12-20T03:00:09Z")
	plan("never", "v", "idle")
	backup("manual", "v", "completed", "local", "2026-06-01T00:00:00Z")
	plan("two", "a", "completed")
	backup("two", "a", "completed", "local", "2026-12-20T03:00:09Z")
	plan("two", "b", "completed")
	backup("two", "b", "completed", "s3", "2026-12-17T03:00:09Z")

	list, err := volumeBackupHealth(ctx, rig.orch, now)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]ServiceBackupHealth{}
	for _, v := range list {
		got[v.ServiceID] = v
	}
	want := map[string]string{"fresh": backupOK, "missed": backupStale, "failed": backupFailed, "never": backupNever, "manual": backupOK, "two": backupStale}
	if len(list) != len(want) {
		t.Fatalf("got %d services, want %d: %+v", len(list), len(want), list)
	}
	for id, state := range want {
		if got[id].State != state {
			t.Errorf("%s = %+v, want %s", id, got[id], state)
		}
	}
	if two := got["two"]; two.LastSuccessAt != "2026-12-17T03:00:09Z" || !slices.Equal(two.Locations, []string{"local", "s3"}) {
		t.Errorf("two volumes = %+v", two)
	}
	if got["failed"].LastSuccessAt != "2026-12-19T03:00:09Z" || got["failed"].FailedAt != "2026-12-20T03:00:09Z" {
		t.Errorf("failed = %+v", got["failed"])
	}

	var body struct {
		Services []map[string]any `json:"services"`
	}
	if rec := rig.call("GET", "/status", ""); rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil || len(body.Services) != len(want) {
		t.Fatalf("status route = %d %s", rec.Code, rec.Body)
	}
}
