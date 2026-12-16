package orchestrator

import (
	"context"
	"sync"

	"gettako.dev/tako/internal/store/db"
)

// deployQueue serializes deployments per service: a service never has two
// pipelines touching its containers at once, and they run in submission order.
type deployQueue struct {
	mu   sync.Mutex
	tail map[string]chan struct{} // serviceID -> done channel of the last queued pipeline

	envMu      sync.Mutex
	pendingEnv map[string]string // serviceID -> queued env redeploy deployment ID
}

// enqueue reserves the next slot for serviceID. Call wait before touching the
// service and release when the pipeline ends.
func (q *deployQueue) enqueue(serviceID string) (wait func(), release func()) {
	q.mu.Lock()
	if q.tail == nil {
		q.tail = make(map[string]chan struct{})
	}
	prev := q.tail[serviceID]
	done := make(chan struct{})
	q.tail[serviceID] = done
	q.mu.Unlock()

	wait = func() {
		if prev != nil {
			<-prev
		}
	}
	release = func() {
		q.mu.Lock()
		if q.tail[serviceID] == done {
			delete(q.tail, serviceID)
		}
		q.mu.Unlock()
		close(done)
	}
	return wait, release
}

// startPipeline queues the pipeline behind any deploy already active for the
// service. The slot is reserved synchronously so submission order is preserved.
// onStart, when set, runs as soon as the pipeline leaves the queue.
func (o *Orchestrator) startPipeline(srv db.Service, depID, previewDomain, previewURL string, onStart func()) {
	wait, release := o.deployQ.enqueue(srv.ID)
	go func() {
		defer release()
		wait()
		if onStart != nil {
			onStart()
		}
		o.runDeploymentPipeline(srv, depID, previewDomain, previewURL)
	}()
}

// TriggerEnvRedeploy redeploys a service so changed env vars apply. Bursts of
// env changes coalesce: while one redeploy is still queued, further calls
// return it instead of creating another, since env vars are read when it runs.
func (o *Orchestrator) TriggerEnvRedeploy(ctx context.Context, serviceID string) (*db.Deployment, error) {
	q := &o.deployQ
	q.envMu.Lock()
	defer q.envMu.Unlock()
	if depID, ok := q.pendingEnv[serviceID]; ok {
		if dep, err := o.queries.GetDeploymentByID(ctx, depID); err == nil {
			return &dep, nil
		}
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
