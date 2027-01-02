package orchestrator

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// moveRig is a service "web" on node a, with a fake agent on nodes a and b that notes every task.
type moveRig struct {
	refuse string // the action agents fail
	t      *testing.T
	orch   *Orchestrator
	mu     sync.Mutex
	log    []string
	// deploy answers a deploy task; nil leaves it running.
	deploy func(depID string) []*takov1.DeployLogChunk
	// fugu answers what is sent to Fugu and the routes.
	fugu func(node, action string) (string, bool)
}

func newMoveRig(t *testing.T) *moveRig {
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "tako.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	oldDelay := cancelSettleTime
	cancelSettleTime = 0
	t.Cleanup(func() { cancelSettleTime = oldDelay })
	rig := &moveRig{t: t, orch: New(database, events.NewBus(), "secret")}
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'p', 'p'), ('q', 'q', 'q')`)
	rig.exec(`INSERT INTO nodes (id, name, ip_address, status, ingress_status) VALUES ('a', 'alpha', '10.0.0.1', 'online', 'active'), ('b', 'beta', '10.0.0.2', 'online', 'active')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES ('s', 'p', 'a', 'Web', 'web', 'image', 'nginx:1', 'healthy')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, ssl, is_primary) VALUES ('d', 's', 'web.test', 1, 1)`)
	rig.exec(`INSERT INTO deployments (id, service_id, status, commit_hash) VALUES ('old', 's', 'live', 'c0ffee11')`)
	for _, node := range []string{"a", "b"} {
		rig.connect(node)
	}
	t.Cleanup(func() {
		time.Sleep(50 * time.Millisecond) // background removals still use the database
		database.Close()
	})
	return rig
}

func (r *moveRig) connect(node string) {
	tasks := make(chan *takov1.MasterTask, 16)
	sess := r.orch.RegisterAgentSession(node, tasks)
	done := make(chan struct{})
	r.t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-done:
				return
			case task := <-tasks:
				if d := task.GetDeploy(); d != nil {
					r.note(node + " deploy " + d.GetCommitHash())
					r.mu.Lock()
					answer := r.deploy
					r.mu.Unlock()
					if answer != nil {
						for _, chunk := range answer(d.GetDeploymentId()) {
							sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_DeployLog{DeployLog: chunk}})
						}
					}
				}
				if act := task.GetContainerAction(); act != nil {
					name, _, _ := strings.Cut(act.GetAction(), ":")
					if name == "remove" || name == "cancel-deploy" {
						r.note(node + " " + name)
					}
					r.mu.Lock()
					refuse, fugu := r.refuse == name, r.fugu
					r.mu.Unlock()
					if fugu != nil && (name == "fugu" || name == "fugu-test" || name == "tako-pro" || name == "addon" || name == "sync-routes") {
						var ok bool
						name, ok = fugu(node, act.GetAction())
						refuse = !ok
					}
					sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
						ContainerActionResult: &takov1.ContainerActionResponse{Success: !refuse, Message: name},
					}})
				}
			}
		}
	}()
}

func (r *moveRig) note(s string) { r.mu.Lock(); defer r.mu.Unlock(); r.log = append(r.log, s) }
func (r *moveRig) tasks() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.log, ", ")
}

func (r *moveRig) exec(q string, args ...any) {
	r.t.Helper()
	if _, err := r.orch.db.Exec(q, args...); err != nil {
		r.t.Fatal(err)
	}
}

func (r *moveRig) str(q string, args ...any) (s string) {
	r.t.Helper()
	if err := r.orch.db.QueryRow(q, args...).Scan(&s); err != nil {
		r.t.Fatal(err)
	}
	return s
}

func (r *moveRig) move() string {
	r.t.Helper()
	dep, err := r.try("b")
	if err != nil {
		r.t.Fatal(err)
	}
	return dep
}

func (r *moveRig) try(target string) (string, error) {
	ctx := context.Background()
	srv, err := r.orch.queries.GetServiceByID(ctx, "s")
	if err != nil {
		r.t.Fatal(err)
	}
	node, err := r.orch.queries.GetNodeByID(ctx, target)
	if err != nil {
		r.t.Fatal(err)
	}
	dep, err := r.orch.MoveServiceToNode(ctx, srv, node)
	if err != nil {
		return "", err
	}
	return dep.ID, nil
}

func (r *moveRig) wait(what string, ok func() bool) {
	r.t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatalf("%s; tasks: %s", what, r.tasks())
}

func (r *moveRig) service() string {
	return r.str(`SELECT node_id || ' ' || status FROM services WHERE id = 's'`)
}
func (r *moveRig) deployment(id string) string {
	return r.str(`SELECT status FROM deployments WHERE id = ?`, id)
}

func live(string) []*takov1.DeployLogChunk {
	return []*takov1.DeployLogChunk{{Step: "Deploy", Message: "started"}, {Step: "Live", Message: "ok"}}
}

func broken(string) []*takov1.DeployLogChunk {
	return []*takov1.DeployLogChunk{{Step: "Health check", Message: "no answer", IsError: true}}
}

func TestMoveDeploysThenLeavesTheOldNode(t *testing.T) {
	rig := newMoveRig(t)
	rig.exec(`UPDATE services SET commit_hash = 'badbad00' WHERE id = 's'`) // a later deploy that failed
	rig.deploy = live
	dep := rig.move()
	rig.wait("the old node was not cleaned up", func() bool { return rig.tasks() == "b deploy c0ffee11, a remove" })
	if got := rig.service(); got != "b healthy" {
		t.Fatalf("service = %q", got)
	}
	rig.wait("the old deployment is still live", func() bool { return rig.deployment("old") == "superseded" && rig.deployment(dep) == "live" })
	if got := rig.str(`SELECT commit_message FROM deployments WHERE id = ?`, dep); got != "Move from alpha to beta" {
		t.Errorf("history says %q", got)
	}
	rig.wait("the log does not say what happened", func() bool {
		return strings.Contains(rig.str(`SELECT logs FROM deployments WHERE id = ?`, dep), "Service moved to beta")
	})
	rig.wait("not audited", func() bool {
		return rig.str(`SELECT COUNT(*) FROM audit_logs WHERE action = 'move_service_node'`) == "1"
	})
	if got := rig.str(`SELECT COUNT(*) FROM service_domains WHERE service_id = 's'`); got != "1" {
		t.Error("the domain was lost")
	}
}

func TestFailedMoveChangesNothing(t *testing.T) {
	rig := newMoveRig(t)
	rig.deploy = broken
	dep := rig.move()
	rig.wait("the target was not cleaned up", func() bool { return rig.tasks() == "b deploy c0ffee11, b cancel-deploy, b remove" })
	if got := rig.service(); got != "a healthy" {
		t.Fatalf("service = %q, want it untouched", got)
	}
	if rig.deployment(dep) != "failed" || rig.deployment("old") != "live" {
		t.Fatalf("deployments = %s, %s", rig.deployment(dep), rig.deployment("old"))
	}
	time.Sleep(700 * time.Millisecond) // an auto rollback would start by now
	if got := rig.str(`SELECT COUNT(*) FROM deployments`); got != "2" {
		t.Errorf("a failed move triggered another deployment")
	}
}

func TestCancelledMoveIsCleanedUpOnTheTarget(t *testing.T) {
	rig := newMoveRig(t)
	dep := rig.move()
	rig.wait("the deploy did not start", func() bool { return rig.tasks() == "b deploy c0ffee11" })
	if _, err := rig.try("b"); !errors.Is(err, ErrMoveBlocked) || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("a second move = %v", err)
	}
	if _, err := rig.orch.CancelDeployment(context.Background(), dep); err != nil {
		t.Fatal(err)
	}
	// The cancel itself and the clean-up both stop the deploy, in either order.
	rig.wait("the target was not cleaned up", func() bool { return strings.Contains(rig.tasks(), "b remove") })
	if strings.Contains(rig.tasks(), "a ") || rig.service() != "a healthy" {
		t.Fatalf("the old node was touched: %s; service %s", rig.tasks(), rig.service())
	}
}

func TestDeployQueuedBehindAMoveFollowsTheService(t *testing.T) {
	rig := newMoveRig(t)
	rig.move()
	rig.wait("the deploy did not start", func() bool { return rig.tasks() == "b deploy c0ffee11" })
	next, err := rig.orch.TriggerDeploy(context.Background(), "s")
	if err != nil {
		t.Fatal(err)
	}
	rig.mu.Lock()
	rig.deploy = live
	rig.mu.Unlock()
	sess := rig.orch.GetAgentSession("b")
	moveID := rig.str(`SELECT id FROM deployments WHERE move_to = 'b'`)
	for _, chunk := range live("") {
		sess.HandleResult(&takov1.AgentTaskResult{TaskId: moveID, Result: &takov1.AgentTaskResult_DeployLog{DeployLog: chunk}})
	}
	rig.wait("the queued deploy did not go live", func() bool { return rig.deployment(next.ID) == "live" })
	if strings.Contains(rig.tasks(), "a deploy") {
		t.Fatalf("it went to the old node: %s", rig.tasks())
	}
	if url := rig.str(`SELECT url FROM deployments WHERE id = ?`, next.ID); !strings.Contains(url, "10-0-0-2") {
		t.Errorf("its address is on the old node: %s", url)
	}
}

// The master restarted while the move ran, so no pipeline knows about it.
func TestInterruptedMoveIsResolvedByTheTarget(t *testing.T) {
	beat := func(rig *moveRig, node string, containers ...*takov1.DeploymentContainerState) {
		for range 10 {
			if _, err := rig.orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: node, ReportsDeployments: true, DeploymentContainers: containers}); err != nil {
				rig.t.Fatal(err)
			}
		}
	}
	const row = `INSERT INTO deployments (id, service_id, status, commit_hash, move_to) VALUES ('m', 's', 'deploying', 'c0ffee11', 'b')`

	rig := newMoveRig(t)
	rig.exec(row)
	beat(rig, "a") // the old node knows nothing of it, which says nothing
	if got := rig.deployment("m"); got != "deploying" {
		t.Fatalf("the old node decided the move: %s", got)
	}
	beat(rig, "b", &takov1.DeploymentContainerState{DeploymentId: "m", ContainerName: "tako-app-web-c0ffee11", State: "running", Routed: true})
	rig.wait("the move was not completed", func() bool { return rig.tasks() == "a remove" })
	if got := rig.service(); got != "b healthy" {
		t.Fatalf("service = %q", got)
	}

	rig = newMoveRig(t)
	rig.exec(row)
	beat(rig, "b")
	rig.wait("the target was not cleaned up", func() bool { return rig.tasks() == "b cancel-deploy, b remove" })
	if got := rig.service(); got != "a healthy" || rig.deployment("m") != "failed" {
		t.Fatalf("service = %q, move = %s", got, rig.deployment("m"))
	}
}

func TestMoveIsRefusedWithTheReason(t *testing.T) {
	for _, tc := range []struct{ change, want string }{
		{`UPDATE services SET volumes = '[{"type":"volume","source":"uploads","target":"/data"}]'`, "volume uploads (/data)"},
		{`UPDATE services SET volumes = '[{"type":"bind","source":"/srv/x","target":"/x"}]'`, "bind mount /srv/x (/x)"},
		{`UPDATE services SET type = 'database'`, "database"},
		{`UPDATE services SET type = 'compose', compose_file = 'services: {}'`, "Compose stack"},
		{`UPDATE services SET status = 'stopped'`, "stopped"},
		{`UPDATE nodes SET ingress_status = 'disabled' WHERE id = 'b'`, "no ingress"},
		{`UPDATE nodes SET ingress_status = 'degraded' WHERE id = 'b'`, "Traefik on node beta is not running"},
		{`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s2', 'q', 'b', 'Web', 'web', 'healthy')`, "already runs a service named web"},
	} {
		rig := newMoveRig(t)
		rig.exec(tc.change)
		if _, err := rig.try("b"); !errors.Is(err, ErrMoveBlocked) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.change, err, tc.want)
		}
		if rig.str(`SELECT COUNT(*) FROM deployments`) != "1" || rig.tasks() != "" {
			t.Errorf("%s: a refused move did something", tc.change)
		}
	}
	for node, want := range map[string]string{"a": "alpha is offline", "b": "beta is offline"} {
		rig := newMoveRig(t)
		rig.orch.UnregisterAgentSession(node)
		if _, err := rig.try("b"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
	rig := newMoveRig(t)
	rig.exec(`DELETE FROM service_domains`)
	rig.exec(`UPDATE nodes SET ingress_status = 'disabled' WHERE id = 'b'`)
	if _, err := rig.try("b"); err != nil {
		t.Errorf("a service without domains needs no ingress: %v", err)
	}
}
