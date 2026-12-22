package orchestrator

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"gettako.dev/tako/internal/events"
)

var (
	scaleCooldownsMu sync.Mutex
	scaleCooldowns   = make(map[string]time.Time)
)

// StartAutoScaler periodically inspects services with auto-scaling enabled and scales replicas up or down based on configured criteria.
func (o *Orchestrator) StartAutoScaler(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}

	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				o.evaluateAutoScaling(ctx)
			}
		}
	}()
}

// EvaluateAutoScaling evaluates auto-scaling rules for all active services.
func (o *Orchestrator) EvaluateAutoScaling(ctx context.Context) {
	o.evaluateAutoScaling(ctx)
}

func (o *Orchestrator) evaluateAutoScaling(ctx context.Context) {
	rows, err := o.db.QueryContext(ctx, `
		SELECT id, name, slug, replicas, auto_scaling_enabled, min_replicas, max_replicas,
		       target_cpu_percent, auto_scaling_metric, target_memory_percent, scale_down_cpu_percent,
		       cooldown_seconds, memory_limit_mb
		FROM services
		WHERE auto_scaling_enabled = 1 AND status IN ('live', 'healthy')
		  AND type NOT IN ('compose', 'docker-compose') AND trim(compose_file) = ''
		  AND node_id NOT IN (SELECT id FROM nodes WHERE draining = 1)
	`)
	if err != nil {
		return
	}
	defer rows.Close()

	type scalingCandidate struct {
		id                  string
		name                string
		slug                string
		replicas            int64
		minReplicas         int64
		maxReplicas         int64
		targetCPUPercent    float64
		metric              string
		targetMemoryPercent float64
		scaleDownCPUPercent float64
		cooldownSeconds     int64
		memoryLimitMB       int64
	}

	var candidates []scalingCandidate
	for rows.Next() {
		var c scalingCandidate
		var enabled int64
		if err := rows.Scan(
			&c.id, &c.name, &c.slug, &c.replicas, &enabled, &c.minReplicas, &c.maxReplicas,
			&c.targetCPUPercent, &c.metric, &c.targetMemoryPercent, &c.scaleDownCPUPercent,
			&c.cooldownSeconds, &c.memoryLimitMB,
		); err == nil {
			if enabled == 1 {
				if c.minReplicas <= 0 {
					c.minReplicas = 1
				}
				if c.maxReplicas < c.minReplicas {
					c.maxReplicas = c.minReplicas
				}
				if c.targetCPUPercent <= 0 {
					c.targetCPUPercent = 80.0
				}
				if c.metric == "" {
					c.metric = "cpu"
				}
				if c.targetMemoryPercent <= 0 {
					c.targetMemoryPercent = 80.0
				}
				if c.scaleDownCPUPercent <= 0 {
					c.scaleDownCPUPercent = 25.0
				}
				if c.cooldownSeconds <= 0 {
					c.cooldownSeconds = 60
				}
				candidates = append(candidates, c)
			}
		}
	}

	now := time.Now()

	for _, c := range candidates {
		// Enforce cooldown stabilization window
		scaleCooldownsMu.Lock()
		lastScaled, hasScaled := scaleCooldowns[c.id]
		scaleCooldownsMu.Unlock()

		cooldownDuration := time.Duration(c.cooldownSeconds) * time.Second
		if hasScaled && now.Sub(lastScaled) < cooldownDuration {
			continue
		}
		// A scale change is a redeploy; wait for the previous one so changes do not pile up.
		if o.deploymentInFlight(ctx, c.id) {
			continue
		}

		pt, hasData := o.GetLatestServiceTelemetry(c.id, c.slug)
		if !hasData || pt.Containers == 0 {
			continue
		}
		// The targets are per replica, the sample is the sum over them.
		pt.CPUPercent /= float64(pt.Containers)

		// Calculate RAM consumption percentage
		memPercent := 0.0
		limitMB := pt.MemoryLimitMB
		if limitMB <= 0 {
			limitMB = c.memoryLimitMB * int64(pt.Containers)
		}
		if limitMB > 0 && pt.MemoryUsedMB > 0 {
			memPercent = (float64(pt.MemoryUsedMB) / float64(limitMB)) * 100.0
		}

		// Determine scale-up and scale-down conditions based on custom metric criteria
		shouldScaleUp := false
		shouldScaleDown := false
		var reason string

		switch c.metric {
		case "memory":
			if memPercent > c.targetMemoryPercent {
				shouldScaleUp = true
				reason = fmt.Sprintf("RAM %.1f%% > Target %.1f%%", memPercent, c.targetMemoryPercent)
			} else if memPercent < (c.targetMemoryPercent * 0.4) {
				shouldScaleDown = true
				reason = fmt.Sprintf("RAM %.1f%% < Low Threshold %.1f%%", memPercent, c.targetMemoryPercent*0.4)
			}
		case "both":
			if pt.CPUPercent > c.targetCPUPercent || memPercent > c.targetMemoryPercent {
				shouldScaleUp = true
				reason = fmt.Sprintf("CPU %.1f%% > %.1f%% OR RAM %.1f%% > %.1f%%", pt.CPUPercent, c.targetCPUPercent, memPercent, c.targetMemoryPercent)
			} else if pt.CPUPercent < c.scaleDownCPUPercent && (memPercent == 0 || memPercent < (c.targetMemoryPercent*0.4)) {
				shouldScaleDown = true
				reason = fmt.Sprintf("CPU %.1f%% < %.1f%% AND RAM %.1f%% < %.1f%%", pt.CPUPercent, c.scaleDownCPUPercent, memPercent, c.targetMemoryPercent*0.4)
			}
		case "cpu":
			fallthrough
		default:
			if pt.CPUPercent > c.targetCPUPercent {
				shouldScaleUp = true
				reason = fmt.Sprintf("CPU %.1f%% > Target %.1f%%", pt.CPUPercent, c.targetCPUPercent)
			} else if pt.CPUPercent < c.scaleDownCPUPercent {
				shouldScaleDown = true
				reason = fmt.Sprintf("CPU %.1f%% < Low Threshold %.1f%%", pt.CPUPercent, c.scaleDownCPUPercent)
			}
		}

		// Execute Scale Up
		if shouldScaleUp && c.replicas < c.maxReplicas {
			newReplicas := c.replicas + 1
			_, err := o.db.ExecContext(ctx, "UPDATE services SET replicas = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", newReplicas, c.id)
			if err == nil {
				scaleCooldownsMu.Lock()
				scaleCooldowns[c.id] = time.Now()
				if len(scaleCooldowns) > 100 {
					cutoff := time.Now().Add(-1 * time.Hour)
					for id, ts := range scaleCooldowns {
						if ts.Before(cutoff) {
							delete(scaleCooldowns, id)
						}
					}
				}
				scaleCooldownsMu.Unlock()

				log.Printf("[autoscaler] scale UP service %s (%s): replicas %d -> %d (%s, cooldown: %ds)",
					c.name, c.id, c.replicas, newReplicas, reason, c.cooldownSeconds)
				o.applyReplicas(ctx, c.id)
				_, _ = o.RecordAudit(ctx, AuditLogInput{
					Action:     "autoscaled_up",
					TargetType: "service",
					TargetID:   c.id,
					TargetName: c.name,
					Metadata: map[string]any{
						"oldReplicas":         c.replicas,
						"newReplicas":         newReplicas,
						"cpuPercent":          pt.CPUPercent,
						"memoryPercent":       memPercent,
						"metric":              c.metric,
						"targetCpuPercent":    c.targetCPUPercent,
						"targetMemoryPercent": c.targetMemoryPercent,
						"reason":              reason,
					},
				})
				o.bus.Publish(events.Event{
					Type: events.EventServiceUpdated,
					Payload: map[string]any{
						"service_id":   c.id,
						"replicas":     newReplicas,
						"scaled_event": "up",
						"reason":       reason,
					},
				})
			}
		} else if shouldScaleDown && c.replicas > c.minReplicas {
			// Execute Scale Down
			newReplicas := c.replicas - 1
			_, err := o.db.ExecContext(ctx, "UPDATE services SET replicas = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", newReplicas, c.id)
			if err == nil {
				scaleCooldownsMu.Lock()
				scaleCooldowns[c.id] = time.Now()
				if len(scaleCooldowns) > 100 {
					cutoff := time.Now().Add(-1 * time.Hour)
					for id, ts := range scaleCooldowns {
						if ts.Before(cutoff) {
							delete(scaleCooldowns, id)
						}
					}
				}
				scaleCooldownsMu.Unlock()

				log.Printf("[autoscaler] scale DOWN service %s (%s): replicas %d -> %d (%s, cooldown: %ds)",
					c.name, c.id, c.replicas, newReplicas, reason, c.cooldownSeconds)
				o.applyReplicas(ctx, c.id)
				_, _ = o.RecordAudit(ctx, AuditLogInput{
					Action:     "autoscaled_down",
					TargetType: "service",
					TargetID:   c.id,
					TargetName: c.name,
					Metadata: map[string]any{
						"oldReplicas":         c.replicas,
						"newReplicas":         newReplicas,
						"cpuPercent":          pt.CPUPercent,
						"memoryPercent":       memPercent,
						"metric":              c.metric,
						"scaleDownCpuPercent": c.scaleDownCPUPercent,
						"reason":              reason,
					},
				})
				o.bus.Publish(events.Event{
					Type: events.EventServiceUpdated,
					Payload: map[string]any{
						"service_id":   c.id,
						"replicas":     newReplicas,
						"scaled_event": "down",
						"reason":       reason,
					},
				})
			}
		}
	}
}

// deploymentInFlight reports whether the service has a deployment that has not finished yet.
func (o *Orchestrator) deploymentInFlight(ctx context.Context, serviceID string) bool {
	var n int
	err := o.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deployments WHERE service_id = ?
		AND status IN ('queued', 'building', 'deploying') AND created_at > datetime('now', ?)`,
		serviceID, staleDeploymentWindow).Scan(&n)
	return err != nil || n > 0
}

// applyReplicas makes the running containers match the service's replica count after autoscaling.
func (o *Orchestrator) applyReplicas(ctx context.Context, serviceID string) {
	if err := o.redeployLive(ctx, serviceID, "autoscale", "Autoscale to %d replicas"); err != nil {
		log.Printf("[autoscaler] could not redeploy %s after scaling: %v", serviceID, err)
	}
}

// ApplyReplicas is applyReplicas for a count somebody set.
func (o *Orchestrator) ApplyReplicas(ctx context.Context, serviceID string) error {
	return o.redeployLive(ctx, serviceID, "scale", "Scale to %d replicas")
}

// redeployLive redeploys the revision that is already live with the service's current replica count:
// containers and load-balancer servers are created from that count at deploy time. A Git service is
// pinned to the live commit so scaling never ships other code.
func (o *Orchestrator) redeployLive(ctx context.Context, serviceID, trigger, message string) error {
	srv, err := o.queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		return err
	}
	commit := ""
	if srv.Repository != "" {
		commit = o.liveCommit(ctx, srv)
	}
	_, err = o.triggerDeployAs(ctx, serviceID, "", commit, trigger, fmt.Sprintf(message, srv.Replicas), nil)
	return err
}
