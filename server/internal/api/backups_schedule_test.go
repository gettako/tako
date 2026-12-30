package api

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func boolPtr(v bool) *bool { return &v }

func TestShouldRunScheduledBackup(t *testing.T) {
	// Reference date: Sunday 2026-06-07
	sun0159 := time.Date(2026, 6, 7, 1, 59, 0, 0, time.UTC)
	sun0200 := time.Date(2026, 6, 7, 2, 0, 0, 0, time.UTC)
	sun0205 := time.Date(2026, 6, 7, 2, 5, 0, 0, time.UTC)
	mon0159 := time.Date(2026, 6, 8, 1, 59, 0, 0, time.UTC)
	mon0200 := time.Date(2026, 6, 8, 2, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		cfg  BackupScheduleConfig
		now  time.Time
		want bool
	}{
		{
			name: "disabled toggle stops daily schedule",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(false),
				Frequency: "daily",
				TimeUTC:   "02:00",
			},
			now:  sun0205,
			want: false,
		},
		{
			name: "disabled toggle stops hourly schedule",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(false),
				Frequency: "hourly",
			},
			now:  sun0205,
			want: false,
		},
		{
			name: "disabled frequency stops backup even when enabled true",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(true),
				Frequency: "disabled",
				TimeUTC:   "02:00",
			},
			now:  sun0205,
			want: false,
		},
		{
			name: "daily before timeUtc does not run",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(true),
				Frequency: "daily",
				TimeUTC:   "02:00",
			},
			now:  sun0159,
			want: false,
		},
		{
			name: "daily at exact timeUtc runs when never run",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(true),
				Frequency: "daily",
				TimeUTC:   "02:00",
			},
			now:  sun0200,
			want: true,
		},
		{
			name: "daily after timeUtc runs when last backup was yesterday",
			cfg: BackupScheduleConfig{
				Enabled:      boolPtr(true),
				Frequency:    "daily",
				TimeUTC:      "02:00",
				LastBackupAt: time.Date(2026, 6, 6, 2, 1, 0, 0, time.UTC).Format(time.RFC3339),
			},
			now:  sun0205,
			want: true,
		},
		{
			name: "daily already ran today at/after timeUtc does not run again",
			cfg: BackupScheduleConfig{
				Enabled:      boolPtr(true),
				Frequency:    "daily",
				TimeUTC:      "02:00",
				LastBackupAt: sun0200.Format(time.RFC3339),
			},
			now:  sun0205,
			want: false,
		},
		{
			name: "daily next day before timeUtc does not run even if >24h not elapsed",
			cfg: BackupScheduleConfig{
				Enabled:      boolPtr(true),
				Frequency:    "daily",
				TimeUTC:      "02:00",
				LastBackupAt: sun0200.Format(time.RFC3339),
			},
			now:  mon0159,
			want: false,
		},
		{
			name: "daily next day at timeUtc runs",
			cfg: BackupScheduleConfig{
				Enabled:      boolPtr(true),
				Frequency:    "daily",
				TimeUTC:      "02:00",
				LastBackupAt: sun0205.Format(time.RFC3339),
			},
			now:  mon0200,
			want: true,
		},
		{
			name: "weekly before Sunday timeUtc does not run",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(true),
				Frequency: "weekly",
				TimeUTC:   "02:00",
			},
			now:  sun0159,
			want: false,
		},
		{
			name: "weekly at Sunday timeUtc runs",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(true),
				Frequency: "weekly",
				TimeUTC:   "02:00",
			},
			now:  sun0200,
			want: true,
		},
		{
			name: "weekly already ran this week does not run again on Monday",
			cfg: BackupScheduleConfig{
				Enabled:      boolPtr(true),
				Frequency:    "weekly",
				TimeUTC:      "02:00",
				LastBackupAt: sun0205.Format(time.RFC3339),
			},
			now:  mon0200,
			want: false,
		},
		{
			name: "hourly runs when never run",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(true),
				Frequency: "hourly",
			},
			now:  sun0200,
			want: true,
		},
		{
			name: "hourly skips when ran 30 minutes ago",
			cfg: BackupScheduleConfig{
				Enabled:      boolPtr(true),
				Frequency:    "hourly",
				LastBackupAt: sun0200.Add(-30 * time.Minute).Format(time.RFC3339),
			},
			now:  sun0200,
			want: false,
		},
		{
			name: "hourly runs when ran 61 minutes ago",
			cfg: BackupScheduleConfig{
				Enabled:      boolPtr(true),
				Frequency:    "hourly",
				LastBackupAt: sun0200.Add(-61 * time.Minute).Format(time.RFC3339),
			},
			now:  sun0200,
			want: true,
		},
		{
			name: "non-UTC input time is evaluated in UTC",
			cfg: BackupScheduleConfig{
				Enabled:   boolPtr(true),
				Frequency: "daily",
				TimeUTC:   "02:00",
			},
			// 03:30 UTC+2 == 01:30 UTC -> before 02:00 UTC
			now:  time.Date(2026, 6, 7, 3, 30, 0, 0, time.FixedZone("UTC+2", 2*3600)),
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldRunScheduledBackup(tc.cfg, tc.now)
			if got != tc.want {
				t.Errorf("shouldRunScheduledBackup(%+v, %s) = %v, want %v", tc.cfg, tc.now.Format(time.RFC3339), got, tc.want)
			}
		})
	}
}

func TestCheckAndRunScheduledBackup_RespectsEnabledToggle(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TAKO_BACKUP_DIR", tempDir)

	database, err := store.OpenDB(filepath.Join(tempDir, "sched.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	ctx := context.Background()

	// Configure daily schedule with enabled=false
	raw, _ := json.Marshal(map[string]any{
		"enabled":       false,
		"frequency":     "daily",
		"timeUtc":       "00:00",
		"retentionDays": 7,
	})
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "backup_schedule",
		Value: string(raw),
	})

	checkAndRunScheduledBackup(ctx, orch)

	if snaps := listStoredSnapshots(ctx, orch); len(snaps) != 0 {
		t.Fatalf("expected 0 snapshots when enabled=false, got %d", len(snaps))
	}
}
