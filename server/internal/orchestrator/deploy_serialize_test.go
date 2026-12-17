package orchestrator_test

import (
	"context"
	"fmt"
	"gettako.dev/tako/internal/testutil"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// fakeAgent plays the worker: it "builds" each deploy for a while, then
// replaces the serving container. It records how many deploys overlapped.
type fakeAgent struct {
	mu         sync.Mutex
	serving    string
	running    int32
	maxRun     int32
	deploys    int32
	headCommit string
	delay      time.Duration
}

func (f *fakeAgent) run(sess *orchestrator.AgentSession, ch chan *takov1.MasterTask, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case task := <-ch:
			d := task.GetDeploy()
			if d == nil {
				continue
			}
			go f.handle(sess, d)
		}
	}
}

func (f *fakeAgent) handle(sess *orchestrator.AgentSession, d *takov1.DeployRequest) {
	n := atomic.AddInt32(&f.running, 1)
	for {
		m := atomic.LoadInt32(&f.maxRun)
		if n <= m || atomic.CompareAndSwapInt32(&f.maxRun, m, n) {
			break
		}
	}
	atomic.AddInt32(&f.deploys, 1)
	commit := d.GetCommitHash()
	if commit == "" {
		commit = f.headCommit
	}
	send := func(step, msg string) {
		sess.HandleResult(&takov1.AgentTaskResult{TaskId: d.GetDeploymentId(), Result: &takov1.AgentTaskResult_DeployLog{
			DeployLog: &takov1.DeployLogChunk{Step: step, Message: msg},
		}})
	}
	send("Clone", fmt.Sprintf("HEAD commit %s: msg (by dev)", commit))
	time.Sleep(f.delay)
	f.mu.Lock()
	f.serving = commit
	f.mu.Unlock()
	atomic.AddInt32(&f.running, -1)
	send("Live", "serving")
}

func (f *fakeAgent) Serving() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.serving
}

func waitStatus(t *testing.T, orch *orchestrator.Orchestrator, depID, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		d, err := orch.GetDeployment(context.Background(), depID)
		if err == nil && d.Status == want {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	d, _ := orch.GetDeployment(context.Background(), depID)
	t.Fatalf("deployment %s: want %s got %s", depID, want, d.Status)
}

func setupRaceService(t *testing.T, delay time.Duration) (*orchestrator.Orchestrator, *fakeAgent, string, func()) {
	orch, _, cleanup := setupTestOrchestrator(t)
	ctx := context.Background()
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "w1", Name: "w1", IpAddress: "10.0.0.2", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	ch := make(chan *takov1.MasterTask, 32)
	sess := orch.RegisterAgentSession("w1", ch)
	agent := &fakeAgent{headCommit: "8643699", delay: delay}
	stop := make(chan struct{})
	go agent.run(sess, ch, stop)

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "proj-finance", NodeID: "w1", Name: "Demo", Slug: "demo", Type: "app", Branch: "main", Ports: []int32{8080}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orch.DB().ExecContext(ctx, "UPDATE services SET repository = 'https://example.invalid/demo.git' WHERE id = ?", srv.ID); err != nil {
		t.Fatal(err)
	}
	return orch, agent, srv.ID, func() { close(stop); orch.UnregisterAgentSession("w1"); cleanup() }
}

func TestDeployRace_EnvRedeployAndRollbackAreSerialized(t *testing.T) {
	orch, agent, svcID, cleanup := setupRaceService(t, 150*time.Millisecond)
	defer cleanup()
	ctx := context.Background()

	old, err := orch.TriggerDeployWithParams(ctx, svcID, "main", "9c7028d")
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, orch, old.ID, "live")
	if _, err := orch.DB().Exec("UPDATE services SET status='healthy' WHERE id=?", svcID); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = orch.TriggerEnvRedeploy(ctx, svcID) }()
	go func() { defer wg.Done(); _, _ = orch.RollbackDeployment(ctx, old.ID) }()
	wg.Wait()

	// wait until every started deploy finished
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var pending int
		_ = orch.DB().QueryRow("SELECT COUNT(*) FROM deployments WHERE service_id=? AND status NOT IN ('live','failed','superseded')", svcID).Scan(&pending)
		if pending == 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	if m := atomic.LoadInt32(&agent.maxRun); m != 1 {
		t.Fatalf("expected at most 1 concurrent deploy, saw %d", m)
	}
	srv, _ := orch.Queries().GetServiceByID(ctx, svcID)
	if srv.CommitHash != agent.Serving() {
		t.Fatalf("DB commit %q != serving container %q", srv.CommitHash, agent.Serving())
	}
}

func TestDeployRace_EnvRedeploysAreCoalesced(t *testing.T) {
	orch, agent, svcID, cleanup := setupRaceService(t, 200*time.Millisecond)
	defer cleanup()
	ctx := context.Background()

	first, err := orch.TriggerEnvRedeploy(ctx, svcID) // starts running
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	// burst while the first is running and a second is queued
	ids := map[string]bool{}
	for i := 0; i < 5; i++ {
		d, err := orch.TriggerEnvRedeploy(ctx, svcID)
		if err != nil {
			t.Fatal(err)
		}
		ids[d.ID] = true
	}
	if len(ids) != 1 {
		t.Fatalf("burst must coalesce into one pending deploy, got %d distinct", len(ids))
	}
	for id := range ids {
		if id == first.ID {
			t.Fatalf("pending redeploy must be separate from the running one")
		}
		waitStatus(t, orch, id, "live")
	}
	if got := atomic.LoadInt32(&agent.deploys); got != 2 {
		t.Fatalf("expected 2 deploys (running + 1 coalesced), got %d", got)
	}
	if atomic.LoadInt32(&agent.maxRun) != 1 {
		t.Fatalf("deploys overlapped")
	}
	_ = strings.TrimSpace
}
