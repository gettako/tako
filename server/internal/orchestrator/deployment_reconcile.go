package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// reconcileMissThreshold is how many consecutive heartbeats must omit a deployment from the
// agent's active list before it counts as interrupted. At the 3s heartbeat this is about 9s,
// far longer than the gap between dispatching a deployment and the agent registering it.
const reconcileMissThreshold = 3

// deployReconciler counts, per node, the heartbeats that missed each in-flight deployment.
type deployReconciler struct {
	mu     sync.Mutex
	misses map[string]map[string]int // nodeID -> deploymentID -> consecutive misses
}

// observe records one heartbeat for nodeID and returns the candidates that have now been missed
// reconcileMissThreshold times in a row. Deployments that are active, or no longer candidates,
// drop out of the count.
func (r *deployReconciler) observe(nodeID string, candidates []string, active map[string]bool) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.misses == nil {
		r.misses = make(map[string]map[string]int)
	}
	prev := r.misses[nodeID]
	next := make(map[string]int, len(candidates))
	var due []string
	for _, id := range candidates {
		if active[id] {
			continue
		}
		next[id] = prev[id] + 1
		if next[id] >= reconcileMissThreshold {
			due = append(due, id)
		}
	}
	r.misses[nodeID] = next
	return due
}

func (r *deployReconciler) forget(nodeID, depID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.misses[nodeID], depID)
}

type interruptedOutcome int

const (
	outcomePending interruptedOutcome = iota
	outcomeLive
	outcomeFailed
)

// decideInterrupted decides what an in-flight deployment turned into, from the containers the
// agent reports for it. It is only called once the agent no longer has an executor for it.
// routeRequired is false for services that serve no HTTP route (databases).
func decideInterrupted(containers []*takov1.DeploymentContainerState, wantReplicas int, routeRequired bool) (interruptedOutcome, string) {
	if len(containers) == 0 {
		return outcomeFailed, "no container was created for this deployment"
	}
	starting := false
	for _, c := range containers {
		if c.GetState() == "completed" {
			continue
		}
		if c.GetState() != "running" {
			return outcomeFailed, fmt.Sprintf("container %s is %s", c.GetContainerName(), c.GetState())
		}
		switch c.GetHealth() {
		case "unhealthy":
			return outcomeFailed, fmt.Sprintf("container %s is unhealthy", c.GetContainerName())
		case "starting":
			starting = true
		}
	}
	if wantReplicas < 1 {
		wantReplicas = 1
	}
	if len(containers) != wantReplicas {
		return outcomeFailed, fmt.Sprintf("expected %d replicas, found %d", wantReplicas, len(containers))
	}
	if routeRequired {
		for _, c := range containers {
			if !c.GetRouted() {
				return outcomeFailed, "interrupted before traffic was switched; the previous deployment is still serving"
			}
		}
	}
	if starting {
		return outcomePending, ""
	}
	return outcomeLive, "containers are running, healthy and routed"
}

// reconcileInterruptedDeployments resolves deployments left in building/deploying on nodeID whose
// executor is gone. It acts only on agents that report deployment state, only after the agent has
// omitted the deployment from its active list for several heartbeats in a row, and never touches a
// deployment the agent still lists as active.
func (o *Orchestrator) reconcileInterruptedDeployments(ctx context.Context, nodeID string, req *takov1.HeartbeatRequest) {
	if !req.GetReportsDeployments() {
		return
	}
	rows, err := o.db.QueryContext(ctx, `SELECT d.id FROM deployments d JOIN services s ON s.id = d.service_id
		WHERE COALESCE(NULLIF(d.move_to, ''), s.node_id) = ? AND d.status IN ('building', 'deploying')`, nodeID)
	if err != nil {
		return
	}
	var candidates []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			candidates = append(candidates, id)
		}
	}
	_ = rows.Close()

	active := make(map[string]bool, len(req.GetActiveDeploymentIds()))
	for _, id := range req.GetActiveDeploymentIds() {
		active[id] = true
	}
	for _, depID := range o.reconciler.observe(nodeID, candidates, active) {
		if o.resolveInterrupted(ctx, nodeID, depID, req) {
			o.reconciler.forget(nodeID, depID)
		}
	}
}

// resolveInterrupted persists the outcome of one interrupted deployment. It reports whether the
// deployment reached a final state.
func (o *Orchestrator) resolveInterrupted(ctx context.Context, nodeID, depID string, req *takov1.HeartbeatRequest) bool {
	dep, err := o.queries.GetDeploymentByID(ctx, depID)
	if err != nil || (dep.Status != "building" && dep.Status != "deploying") {
		return err == nil
	}
	srv, err := o.queries.GetServiceByID(ctx, dep.ServiceID)
	if err != nil {
		return false
	}
	compose := IsCompose(srv)
	if compose && !req.GetReportsComposeDeployments() {
		return false // an older agent, whose containers say nothing about the deployment
	}

	var mine []*takov1.DeploymentContainerState
	for _, c := range req.GetDeploymentContainers() {
		if c.GetDeploymentId() == depID {
			mine = append(mine, c)
		}
	}
	replicas := int(srv.Replicas)
	if compose {
		replicas = len(mine) // the stack decides how many containers it has
	}
	outcome, reason := decideInterrupted(mine, replicas, srv.Type != "database")
	if compose && len(mine) == 0 {
		reason = "the agent did not finish it, so the stack may be partly updated"
	}
	if outcome == outcomePending {
		return false
	}

	now := time.Now().UTC()
	status := "failed"
	stepStatus := "failed"
	if outcome == outcomeLive {
		status, stepStatus = "live", "success"
	}
	var steps []DeploymentStepJSON
	_ = json.Unmarshal([]byte(dep.Steps), &steps)
	endRunningSteps(steps, stepStatus, now)
	stepsBytes, _ := json.Marshal(steps)
	logMsg := fmt.Sprintf("[%s] [Reconcile] The agent no longer runs this deployment: %s. Marked %s.\n", now.Format("15:04:05"), reason, status)
	durationMs := now.Sub(dep.CreatedAt).Milliseconds()

	// Persist before stopping the pipeline so its 15 minute timeout can never overwrite the result.
	if err := o.queries.UpdateDeploymentStatus(ctx, db.UpdateDeploymentStatusParams{
		ID:         depID,
		Status:     status,
		DurationMs: durationMs,
		FinishedAt: sql.NullTime{Time: now, Valid: true},
		Steps:      string(stepsBytes),
		Logs:       dep.Logs + logMsg,
		Url:        dep.Url,
	}); err != nil {
		return false
	}
	moveTo := o.moveTarget(ctx, depID)
	if moveTo != "" && outcome == outcomeLive {
		o.completeMove(ctx, srv, depID, moveTo)
	}
	if running := o.deployQ.cancelPipeline(depID); !running && moveTo != "" && outcome == outcomeFailed {
		// The master restarted during the move, so no pipeline is left to clean up after it. A new
		// attempt waits until this is done.
		wait, release := o.deployQ.enqueue(srv.ID)
		go func() {
			defer release()
			wait()
			o.abandonMove(context.WithoutCancel(ctx), srv, depID, moveTo)
		}()
	}
	log.Printf("[orchestrator] reconciled interrupted deployment %s on %s: %s (%s)", depID, nodeID, status, reason)

	serviceStatus := ""
	if outcome == outcomeLive {
		o.clearImageCheck(ctx, srv.ID)
		o.refreshIconSoon(srv.ID)
		serviceStatus = "healthy"
		_, _ = o.db.ExecContext(ctx, "UPDATE deployments SET status = 'superseded' WHERE service_id = ? AND id != ? AND status = 'live'", srv.ID, depID)
		if dep.CommitHash != "" {
			_, _ = o.db.ExecContext(ctx, "UPDATE services SET commit_hash = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", dep.CommitHash, srv.ID)
			srv.CommitHash = dep.CommitHash
		}
		_, _ = o.db.ExecContext(ctx, "UPDATE deployments SET config_snapshot = ? WHERE id = ?", o.marshalDeploymentConfigSnapshot(ctx, srv), depID)
	} else {
		// A failed deployment only takes the service down if nothing else is serving it.
		var serving int
		_ = o.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM deployments WHERE service_id = ? AND id != ? AND status = 'live'", srv.ID, depID).Scan(&serving)
		if serving == 0 {
			serviceStatus = "error"
		}
	}
	if serviceStatus != "" {
		_ = o.queries.UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: serviceStatus})
		o.bus.Publish(events.Event{Type: events.EventServiceUpdated, Payload: map[string]any{"service_id": srv.ID, "status": serviceStatus}})
	}
	o.bus.Publish(events.Event{Type: events.EventDeploymentLog, Payload: map[string]any{
		"deployment_id": depID, "service_id": srv.ID, "step": "Reconcile", "message": logMsg,
		"status": status, "is_error": status == "failed", "steps": steps,
	}})
	o.DispatchDeploymentNotification(ctx, DeploymentNotificationData{
		ServiceName: srv.Name, CommitHash: dep.CommitHash, Branch: dep.Branch,
		Status: status, DurationMs: durationMs, URL: dep.Url, ErrorMsg: reason,
	})
	return true
}
