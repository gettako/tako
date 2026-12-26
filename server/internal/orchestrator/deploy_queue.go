package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
)

// deployQueue serializes deployments per service: a service never has two
// pipelines touching its containers at once, and they run in submission order.
// It also tracks cancellation state and active pipeline cancel functions per deployment ID.
type deployQueue struct {
	mu     sync.Mutex
	tail   map[string]chan struct{} // serviceID -> done channel of the last queued pipeline
	held   map[string]bool          // serviceID -> a volume restore holds the slot
	acting map[string]int           // serviceID -> manual starts, stops and restarts under way

	envMu      sync.Mutex
	pendingEnv map[string]string // serviceID -> queued env redeploy deployment ID

	cancelMu      sync.Mutex
	cancelled     map[string]bool               // depID -> true if cancellation requested
	activeCancels map[string]context.CancelFunc // depID -> cancel func for running pipeline
}

// isCancelled reports whether depID has been marked cancelled.
func (q *deployQueue) isCancelled(depID string) bool {
	q.cancelMu.Lock()
	defer q.cancelMu.Unlock()
	return q.cancelled[depID]
}

// markCancelled marks depID as cancelled and returns its running cancel func if active.
func (q *deployQueue) markCancelled(depID string) context.CancelFunc {
	q.cancelMu.Lock()
	defer q.cancelMu.Unlock()
	if q.cancelled == nil {
		q.cancelled = make(map[string]bool)
	}
	q.cancelled[depID] = true
	return q.activeCancels[depID]
}

// registerActive binds a cancel func to a running deployment unless already cancelled.
func (q *deployQueue) registerActive(depID string, cancel context.CancelFunc) bool {
	q.cancelMu.Lock()
	defer q.cancelMu.Unlock()
	if q.cancelled[depID] {
		return false
	}
	if q.activeCancels == nil {
		q.activeCancels = make(map[string]context.CancelFunc)
	}
	q.activeCancels[depID] = cancel
	return true
}

// unregisterActive cleans up active cancel tracking once a pipeline exits.
func (q *deployQueue) unregisterActive(depID string) {
	q.cancelMu.Lock()
	defer q.cancelMu.Unlock()
	delete(q.activeCancels, depID)
	delete(q.cancelled, depID)
}

// clearPendingEnv clears the coalesced env redeploy pointer if it references depID.
func (q *deployQueue) clearPendingEnv(serviceID, depID string) {
	q.envMu.Lock()
	defer q.envMu.Unlock()
	if q.pendingEnv[serviceID] == depID {
		delete(q.pendingEnv, serviceID)
	}
}

// enqueue reserves the next slot for serviceID. Call wait before touching the
// service and release when the pipeline ends.
func (q *deployQueue) enqueue(serviceID string) (wait func(), release func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	prev := q.tail[serviceID]
	wait = func() {
		if prev != nil {
			<-prev
		}
	}
	return wait, q.takeSlot(serviceID)
}

// takeSlot puts a slot at the end of the queue. The caller holds q.mu.
func (q *deployQueue) takeSlot(serviceID string) (release func()) {
	if q.tail == nil {
		q.tail = make(map[string]chan struct{})
	}
	done := make(chan struct{})
	q.tail[serviceID] = done
	return func() {
		q.mu.Lock()
		if q.tail[serviceID] == done {
			delete(q.tail, serviceID)
		}
		q.mu.Unlock()
		close(done)
	}
}

// HoldService keeps the deployments and moves of a service waiting, and refuses a manual start, stop
// or restart, until release is called. It reports false, and holds nothing, while one of them is
// running or waiting already.
func (o *Orchestrator) HoldService(serviceID string) (release func(), ok bool) {
	q := &o.deployQ
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.tail[serviceID] != nil || q.acting[serviceID] > 0 {
		return nil, false
	}
	if q.held == nil {
		q.held = make(map[string]bool)
	}
	q.held[serviceID] = true
	leave := q.takeSlot(serviceID)
	return func() {
		q.mu.Lock()
		delete(q.held, serviceID)
		q.mu.Unlock()
		leave()
	}, true
}

// BeginManualAction announces a start, stop or restart. It reports false while the service is held.
func (o *Orchestrator) BeginManualAction(serviceID string) (end func(), ok bool) {
	q := &o.deployQ
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.held[serviceID] {
		return nil, false
	}
	if q.acting == nil {
		q.acting = make(map[string]int)
	}
	q.acting[serviceID]++
	return func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.acting[serviceID]--; q.acting[serviceID] == 0 {
			delete(q.acting, serviceID)
		}
	}, true
}

// startPipeline queues the pipeline behind any deploy already active for the
// service. The slot is reserved synchronously so submission order is preserved.
// onStart, when set, runs as soon as the pipeline leaves the queue.
func (o *Orchestrator) startPipeline(srv db.Service, depID, previewDomain, previewURL string, onStart func()) {
	wait, release := o.deployQ.enqueue(srv.ID)
	go func() {
		defer release()
		wait()
		if o.moveTarget(context.Background(), depID) != "" {
			o.moveSlots <- struct{}{}
			defer func() { <-o.moveSlots }()
		}
		if o.deployQ.isCancelled(depID) || o.skipForNewerPush(context.Background(), depID) {
			o.deployQ.unregisterActive(depID)
			return
		}
		if onStart != nil {
			onStart()
		}
		o.runDeploymentPipeline(srv, depID, previewDomain, previewURL)
	}()
}

// pushTrigger marks deployments started by a push or a tag.
const pushTrigger = "push"

// skipForNewerPush ends a push deployment whose turn came after a later push joined the queue: only
// the newest commit is worth deploying.
func (o *Orchestrator) skipForNewerPush(ctx context.Context, depID string) bool {
	var newer string
	err := o.db.QueryRowContext(ctx, `SELECT n.commit_hash FROM deployments d JOIN deployments n ON n.service_id = d.service_id
		WHERE d.id = ?1 AND d.trigger = ?2 AND n.trigger = ?2 AND n.status = 'queued' AND n.rowid > d.rowid
		ORDER BY n.rowid DESC LIMIT 1`, depID, pushTrigger).Scan(&newer)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	var dep db.Deployment
	if err == nil {
		dep, err = o.queries.GetDeploymentByID(ctx, depID)
	}
	if err != nil {
		log.Printf("[orchestrator] looking for a newer push than %s: %v", depID, err)
		return false
	}
	now := time.Now().UTC()
	at := formatStepTime(now)
	reason := "Skipped: a newer push (" + newer[:min(7, len(newer))] + ") is deployed instead"
	line := fmt.Sprintf("[%s] %s\n", now.Format("15:04:05"), reason)
	var steps []DeploymentStepJSON
	_ = json.Unmarshal([]byte(dep.Steps), &steps) // written by createDeployment
	endRunningSteps(steps, "success", now)
	steps = append(steps, DeploymentStepJSON{Name: "Skipped", Status: "skipped", StartedAt: at, FinishedAt: at, Logs: []string{reason}})
	stepsJSON, _ := json.Marshal(steps)
	if err := o.endDeployment(ctx, dep.ServiceID, db.UpdateDeploymentStatusParams{
		ID: depID, Status: "skipped", DurationMs: now.Sub(dep.CreatedAt).Milliseconds(),
		FinishedAt: sql.NullTime{Time: now, Valid: true}, Steps: string(stepsJSON), Logs: dep.Logs + line, Url: "",
	}); err != nil {
		log.Printf("[orchestrator] skipping %s for a newer push: %v", depID, err)
		return false
	}
	o.bus.Publish(events.Event{Type: events.EventDeploymentLog, Payload: map[string]any{
		"deployment_id": depID, "service_id": dep.ServiceID, "step": "Skipped", "message": line,
		"status": "skipped", "done": true, "steps": steps,
	}})
	return true
}

// TriggerEnvRedeploy redeploys a service so changed env vars apply. Bursts of
// env changes coalesce: while one redeploy is still queued, further calls
// return it instead of creating another, since env vars are read when it runs.
func (o *Orchestrator) TriggerEnvRedeploy(ctx context.Context, serviceID string) (*db.Deployment, error) {
	q := &o.deployQ
	q.envMu.Lock()
	defer q.envMu.Unlock()
	if depID, ok := q.pendingEnv[serviceID]; ok {
		if !q.isCancelled(depID) {
			if dep, err := o.queries.GetDeploymentByID(ctx, depID); err == nil && dep.Status == "queued" {
				return &dep, nil
			}
		}
		delete(q.pendingEnv, serviceID)
	}
	dep, err := o.triggerDeploy(ctx, serviceID, "", "", func() {
		q.envMu.Lock()
		defer q.envMu.Unlock()
		if q.pendingEnv[serviceID] != "" {
			delete(q.pendingEnv, serviceID)
		}
	})
	if err != nil {
		return nil, err
	}
	if q.pendingEnv == nil {
		q.pendingEnv = make(map[string]string)
	}
	q.pendingEnv[serviceID] = dep.ID
	return dep, nil
}

// cancelPipeline stops the running pipeline for depID without marking it cancelled, for a
// deployment that was resolved some other way. It reports whether a pipeline was running.
func (q *deployQueue) cancelPipeline(depID string) bool {
	q.cancelMu.Lock()
	cancel := q.activeCancels[depID]
	q.cancelMu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}
