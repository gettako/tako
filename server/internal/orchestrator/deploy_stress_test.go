package orchestrator_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeployStress_ConcurrentEnvRollbackAndManualDeploy(t *testing.T) {
	orch, agent, svcID, cleanup := setupRaceService(t, 25*time.Millisecond)
	defer cleanup()
	ctx := context.Background()

	initial, err := orch.TriggerDeployWithParams(ctx, svcID, "main", "9c7028d")
	if err != nil {
		t.Fatalf("initial deploy: %v", err)
	}
	waitStatus(t, orch, initial.ID, "live")

	const workers = 15
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			switch i % 3 {
			case 0:
				_, _ = orch.TriggerEnvRedeploy(ctx, svcID)
			case 1:
				_, _ = orch.RollbackDeployment(ctx, initial.ID)
			case 2:
				_, _ = orch.TriggerDeploy(ctx, svcID)
			}
		}()
	}
	wg.Wait()

	// Wait until all queued/building/deploying records for this service settle.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		deps, err := orch.Queries().ListDeploymentsByService(ctx, svcID)
		if err == nil {
			active := 0
			for _, d := range deps {
				if d.Status == "queued" || d.Status == "building" || d.Status == "deploying" {
					active++
				}
			}
			if active == 0 && atomic.LoadInt32(&agent.running) == 0 {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}

	if got := atomic.LoadInt32(&agent.maxRun); got != 1 {
		t.Fatalf("concurrent deploys overlapped on the same service: maxRun=%d want 1", got)
	}

	deps, err := orch.Queries().ListDeploymentsByService(ctx, svcID)
	if err != nil {
		t.Fatalf("list deployments: %v", err)
	}
	liveCount := 0
	var liveCommit string
	for _, d := range deps {
		if d.Status == "live" {
			liveCount++
			liveCommit = d.CommitHash
		}
	}
	if liveCount != 1 {
		t.Fatalf("expected exactly 1 live deployment after stress, got %d", liveCount)
	}

	srv, err := orch.Queries().GetServiceByID(ctx, svcID)
	if err != nil {
		t.Fatalf("get service: %v", err)
	}
	if srv.CommitHash != agent.Serving() || liveCommit != agent.Serving() {
		t.Fatalf("state drift after stress: db service=%q db live=%q container=%q", srv.CommitHash, liveCommit, agent.Serving())
	}
}
