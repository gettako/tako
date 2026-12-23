package orchestrator

import (
	"context"
	"database/sql"
	"math"
	"testing"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// fillMetrics records a sample every 20 seconds for two nodes, from ago until now.
func (r *moveRig) fillMetrics(now time.Time, ago time.Duration) {
	r.exec(`WITH RECURSIVE t(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM t WHERE i < ?1)
		INSERT INTO node_metrics (node_id, cpu_percent, memory_used_mb, memory_total_mb, disk_used_gb, disk_total_gb, network_rx_kbps, network_tx_kbps, recorded_at)
		SELECT n.id, i % 90, 1000 + i % 500, 8192, 20, 100, i % 70, i % 30, datetime(?2, '-' || (i * 20) || ' seconds') FROM t, nodes n`,
		int(ago/(20*time.Second)), now.UTC().Format(metricsTime))
}

func (r *moveRig) metricRows(from, to time.Duration, now time.Time) int {
	r.t.Helper()
	var n int
	if err := r.orch.db.QueryRow("SELECT COUNT(*) FROM node_metrics WHERE recorded_at >= ? AND recorded_at < ?",
		now.UTC().Add(-from).Format(metricsTime), now.UTC().Add(-to).Format(metricsTime)).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// #375: 459,961 rows after sixteen days, and nothing was deleted before ninety.
func TestNodeMetricsStopGrowing(t *testing.T) {
	ctx := context.Background()
	rig := newMoveRig(t)
	now := time.Now().UTC().Truncate(time.Second)
	rig.fillMetrics(now, 10*24*time.Hour)
	recent := rig.metricRows(rawMetricsWindow, 0, now)
	cluster := func() []db.ListClusterMetricsRow {
		rows, err := rig.orch.queries.ListClusterMetrics(ctx, sql.NullString{String: "-604000", Valid: true})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := cluster()

	if err := rig.orch.retention.compactNodeMetrics(ctx, now); err != nil {
		t.Fatal(err)
	}
	if n := rig.metricRows(1000*24*time.Hour, metricsWindow, now); n != 0 {
		t.Errorf("%d rows older than any graph", n)
	}
	if n := rig.metricRows(rawMetricsWindow, 0, now); n != recent {
		t.Errorf("recent samples went from %d to %d", recent, n)
	}
	limit := 2 * (int((metricsWindow - rawMetricsWindow).Minutes()) + 2)
	if n := rig.metricRows(metricsWindow, rawMetricsWindow+time.Minute, now); n > limit || n < limit-10 {
		t.Errorf("%d older rows, want one per node and minute (%d)", n, limit)
	}

	// The seven day graph has the same points as before, from the end back. The range cuts into its
	// first minute, which may go.
	after := cluster()
	if len(after) < len(before)-2 {
		t.Fatalf("the cluster graph went from %d to %d points", len(before), len(after))
	}
	for i := 1; i <= len(before)-3; i++ {
		b, a := before[len(before)-i], after[len(after)-i]
		if a.RecordedAt[:16] != b.RecordedAt[:16] || math.Abs(a.AvgCpuPercent.Float64-b.AvgCpuPercent.Float64) > 1e-6 ||
			math.Abs(a.TotalNetworkRxKbps.Float64-b.TotalNetworkRxKbps.Float64) > 1e-6 ||
			math.Abs(a.TotalMemoryUsedMb.Float64-b.TotalMemoryUsedMb.Float64) > 1.01 {
			t.Fatalf("point %d changed from %+v to %+v", i, b, a)
		}
	}

	// Another run changes nothing, and a day later the table is as large as today.
	total := rig.metricRows(1000*24*time.Hour, 0, now)
	if err := rig.orch.retention.compactNodeMetrics(ctx, now); err != nil {
		t.Fatal(err)
	}
	if n := rig.metricRows(1000*24*time.Hour, 0, now); n != total {
		t.Errorf("a second run left %d of %d rows", n, total)
	}
	tomorrow := now.Add(24 * time.Hour)
	rig.fillMetrics(tomorrow, 24*time.Hour-20*time.Second)
	if err := rig.orch.retention.compactNodeMetrics(ctx, tomorrow); err != nil {
		t.Fatal(err)
	}
	if n := rig.metricRows(1000*24*time.Hour, 0, tomorrow); math.Abs(float64(n-total)) > 10 {
		t.Errorf("after another day there are %d rows instead of %d", n, total)
	}
}

// #375: the periodic cleanup has to do it, not only the function.
func TestRetentionCleanupCompactsNodeMetrics(t *testing.T) {
	rig := newMoveRig(t)
	now := time.Now().UTC()
	rig.fillMetrics(now, 8*24*time.Hour)
	before := rig.metricRows(1000*24*time.Hour, 0, now)
	rig.orch.RunRetentionCleanup(context.Background(), 90)
	if n := rig.metricRows(1000*24*time.Hour, 0, now.Add(time.Minute)); n > before/2 {
		t.Errorf("%d of %d rows left", n, before)
	}
}
