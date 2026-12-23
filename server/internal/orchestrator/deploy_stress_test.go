package orchestrator_test

import (
	"context"
	"gettako.dev/tako/internal/testutil"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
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

	// Wait until all records of this service settle. A finished deployment turns live a few queries
	// before the previous one is superseded and the service takes its commit.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		deps, err := orch.Queries().ListDeploymentsByService(ctx, svcID)
		if err == nil {
			active, live := 0, 0
			for _, d := range deps {
				switch d.Status {
				case "queued", "building", "deploying":
					active++
				case "live":
					live++
				}
			}
			srv, err := orch.Queries().GetServiceByID(ctx, svcID)
			if err == nil && active == 0 && live == 1 && srv.CommitHash == agent.Serving() && atomic.LoadInt32(&agent.running) == 0 {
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

func TestDeployRace_CachedRollbackSyncsServiceCommit(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()

	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId: "w-cache", Name: "w-cache", IpAddress: "10.0.0.3", Role: "worker",
	}); err != nil {
		t.Fatal(err)
	}
	ch := make(chan *takov1.MasterTask, 16)
	sess := orch.RegisterAgentSession("w-cache", ch)
	defer orch.UnregisterAgentSession("w-cache")

	stop := make(chan struct{})
	defer close(stop)
	var servingMu sync.Mutex
	var serving string
	go func() {
		for {
			select {
			case <-stop:
				return
			case task := <-ch:
				d := task.GetDeploy()
				if d == nil {
					continue
				}
				commit := d.GetCommitHash()
				send := func(step, msg string) {
					sess.HandleResult(&takov1.AgentTaskResult{
						TaskId: d.GetDeploymentId(),
						Result: &takov1.AgentTaskResult_DeployLog{
							DeployLog: &takov1.DeployLogChunk{Step: step, Message: msg},
						},
					})
				}
				if commit == "" {
					// Fresh git clone for env redeploy -> emits HEAD commit log
					commit = "8643699"
					send("Clone", "HEAD commit 8643699: new main (by dev)")
				} else {
					// Cached image rollback -> agent skips git clone and does NOT emit HEAD commit log
					send("Build", "Using cached local image for commit "+commit)
				}
				time.Sleep(30 * time.Millisecond)
				servingMu.Lock()
				serving = commit
				servingMu.Unlock()
				send("Live", "serving")
			}
		}
	}()

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-finance", NodeID: "w-cache", Name: "CacheDemo", Slug: "cache-demo", Type: "app", Branch: "main", Ports: []int32{8080},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orch.DB().ExecContext(ctx, "UPDATE services SET repository = 'https://example.invalid/demo.git' WHERE id = ?", srv.ID); err != nil {
		t.Fatal(err)
	}

	oldDep, err := orch.TriggerDeployWithParams(ctx, srv.ID, "main", "9c7028d")
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, orch, oldDep.ID, "live")

	// Queue env redeploy (resolves to 8643699) followed immediately by cached rollback (9c7028d)
	envDep, err := orch.TriggerEnvRedeploy(ctx, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	rbDep, err := orch.RollbackDeployment(ctx, oldDep.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, orch, rbDep.ID, "live")
	_ = envDep

	// The commit is recorded shortly after the deployment turns live.
	var gotSrv db.Service
	for range 200 {
		if gotSrv, err = orch.Queries().GetServiceByID(ctx, srv.ID); err != nil {
			t.Fatal(err)
		}
		if gotSrv.CommitHash == "9c7028d" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	servingMu.Lock()
	gotServing := serving
	servingMu.Unlock()
	if gotSrv.CommitHash != "9c7028d" || gotServing != "9c7028d" {
		t.Fatalf("cached rollback left service commit out of sync: db=%q serving=%q want 9c7028d", gotSrv.CommitHash, gotServing)
	}
}
