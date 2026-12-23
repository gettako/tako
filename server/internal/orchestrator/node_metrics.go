package orchestrator

import (
	"context"
	"fmt"
	"time"
)

const (
	// rawMetricsWindow keeps every sample for the ranges that show more than one a minute.
	rawMetricsWindow = 6 * time.Hour
	// metricsWindow is the longest range the API answers.
	metricsWindow = 7 * 24 * time.Hour

	metricsTime = "2006-01-02 15:04:05" // as CURRENT_TIMESTAMP writes it
)

// compactNodeMetrics keeps node_metrics at a fixed size per node: it drops samples that no graph
// shows any more and averages the older ones to one a minute, as the cluster graph already does.
// Every hour is a transaction of its own, so heartbeats do not wait long on the first run.
func (c *RetentionCleaner) compactNodeMetrics(ctx context.Context, now time.Time) error {
	oldest := now.UTC().Add(-metricsWindow)
	for {
		res, err := c.db.ExecContext(ctx, `DELETE FROM node_metrics WHERE id IN
			(SELECT id FROM node_metrics WHERE recorded_at < ? LIMIT 20000)`, oldest.Format(metricsTime))
		if err != nil {
			return fmt.Errorf("drop old samples: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			break
		}
	}
	end := now.UTC().Add(-rawMetricsWindow).Truncate(time.Minute)
	for from := oldest.Truncate(time.Minute); from.Before(end); from = from.Add(time.Hour) {
		to := from.Add(time.Hour)
		if to.After(end) {
			to = end
		}
		if err := c.averageMinutes(ctx, from.Format(metricsTime), to.Format(metricsTime)); err != nil {
			return fmt.Errorf("average the samples from %s: %w", from.Format(metricsTime), err)
		}
	}
	return nil
}

// averageMinutes leaves one sample per node and minute between from and to. The first sample of the
// minute stays and takes the averages; a minute that has only one is not written again.
func (c *RetentionCleaner) averageMinutes(ctx context.Context, from, to string) error {
	var crowded bool
	err := c.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM node_metrics WHERE recorded_at >= ? AND recorded_at < ?
		GROUP BY node_id, substr(recorded_at, 1, 16) HAVING COUNT(*) > 1)`, from, to).Scan(&crowded)
	if err != nil || !crowded {
		return err
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE node_metrics SET
			cpu_percent = m.cpu, memory_used_mb = m.mem, memory_total_mb = m.mem_total,
			disk_used_gb = m.disk, disk_total_gb = m.disk_total, network_rx_kbps = m.rx, network_tx_kbps = m.tx
		FROM (SELECT MIN(id) AS keep, AVG(cpu_percent) AS cpu,
				CAST(ROUND(AVG(memory_used_mb)) AS INTEGER) AS mem, MAX(memory_total_mb) AS mem_total,
				CAST(ROUND(AVG(disk_used_gb)) AS INTEGER) AS disk, MAX(disk_total_gb) AS disk_total,
				AVG(network_rx_kbps) AS rx, AVG(network_tx_kbps) AS tx
			FROM node_metrics WHERE recorded_at >= ?1 AND recorded_at < ?2
			GROUP BY node_id, substr(recorded_at, 1, 16) HAVING COUNT(*) > 1) AS m
		WHERE node_metrics.id = m.keep`, from, to); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM node_metrics WHERE recorded_at >= ?1 AND recorded_at < ?2 AND id NOT IN
		(SELECT MIN(id) FROM node_metrics WHERE recorded_at >= ?1 AND recorded_at < ?2
			GROUP BY node_id, substr(recorded_at, 1, 16))`, from, to); err != nil {
		return err
	}
	return tx.Commit()
}
