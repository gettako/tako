package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func (r *moveRig) node(id string) db.Node {
	r.t.Helper()
	n, err := r.orch.queries.GetNodeByID(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *moveRig) drain(id string, on bool) {
	r.t.Helper()
	if err := r.orch.SetNodeDraining(context.Background(), r.node(id), on); err != nil {
		r.t.Fatal(err)
	}
}

func TestDrainingNodeTakesNothingNew(t *testing.T) {
	rig := newMoveRig(t)
	ctx := context.Background()
	rig.exec(`UPDATE services SET commit_hash = 'c0ffee11', auto_scaling_enabled = 1, replicas = 1, min_replicas = 1, max_replicas = 5, target_cpu_percent = 50 WHERE id = 's'`)
	rig.drain("a", true)

	for name, deploy := range map[string]func() error{
		"deploy":   func() error { _, err := rig.orch.TriggerDeployWithParams(ctx, "s", "", "deadbeef"); return err },
		"env":      func() error { _, err := rig.orch.TriggerEnvRedeploy(ctx, "s"); return err },
		"rollback": func() error { _, err := rig.orch.RollbackDeployment(ctx, "old"); return err },
		"create": func() error {
			_, err := rig.orch.CreateService(ctx, CreateServiceParams{ProjectID: "p", NodeID: "a", Name: "New", Image: "nginx:1"})
			return err
		},
	} {
		if err := deploy(); !errors.Is(err, ErrNodeDraining) || !strings.Contains(err.Error(), "alpha") {
			t.Errorf("%s = %v", name, err)
		}
	}
	if got := rig.str("SELECT commit_hash FROM services WHERE id = 's'"); got != "c0ffee11" {
		t.Errorf("a refused deploy changed the commit to %s", got)
	}

	rig.orch.telemetry.RecordContainerSamples([]*takov1.ContainerTelemetry{{ServiceId: "s", ServiceSlug: "web", State: "running", CpuPercent: 99}})
	rig.orch.EvaluateAutoScaling(ctx)
	if got := rig.str("SELECT replicas FROM services WHERE id = 's'"); got != "1" {
		t.Errorf("scaled to %s replicas that are never deployed", got)
	}

	// Without a node of its own choice, a new service goes elsewhere.
	srv, err := rig.orch.CreateService(ctx, CreateServiceParams{ProjectID: "p", Name: "Anywhere", Image: "nginx:1"})
	if err != nil || srv.NodeID != "b" {
		t.Errorf("created on %q, %v", srv.NodeID, err)
	}

	rig.drain("a", false)
	if _, err := rig.orch.TriggerDeploy(ctx, "s"); err != nil {
		t.Errorf("deploy after draining stopped: %v", err)
	}
	rig.drain("b", true)
	if _, err := rig.try("b"); err == nil || !strings.Contains(err.Error(), "node beta is being drained") {
		t.Errorf("move to a draining node = %v", err)
	}
}

func TestDrainedOnceEveryServiceHasLeft(t *testing.T) {
	rig := newMoveRig(t)
	drained := func(id string) bool { return rig.orch.NodeDrained(context.Background(), rig.node(id)) }
	for i := range 4 {
		rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES (?1, 'p', 'a', ?1, ?1, 'image', 'nginx:1', 'healthy')`, fmt.Sprint("x", i))
	}
	rig.drain("a", true)
	if drained("a") || drained("b") {
		t.Fatal("a has services, and b is not being drained")
	}

	// All moves are queued at once, but only a few run together.
	ctx := context.Background()
	services, _ := rig.orch.queries.ListServicesByNode(ctx, "a")
	for _, srv := range services {
		if _, err := rig.orch.MoveServiceToNode(ctx, srv, rig.node("b")); err != nil {
			t.Fatal(err)
		}
	}
	running := func() int { return strings.Count(rig.tasks(), "b deploy") }
	rig.wait("the first moves", func() bool { return running() == movesAtOnce })
	time.Sleep(100 * time.Millisecond)
	if running() != movesAtOnce {
		t.Fatalf("%d moves at once", running())
	}
	// Which move gets a free place next is not known, so every one is answered until all are done.
	session := rig.orch.GetAgentSession("b")
	rig.wait("every move", func() bool {
		for _, srv := range services {
			session.HandleResult(&takov1.AgentTaskResult{
				TaskId: rig.str("SELECT id FROM deployments WHERE service_id = ? AND move_to = 'b'", srv.ID),
				Result: &takov1.AgentTaskResult_DeployLog{DeployLog: &takov1.DeployLogChunk{Step: "Live", Message: "serving"}},
			})
		}
		return rig.str("SELECT COUNT(*) FROM services WHERE node_id = 'a'") == "0"
	})
	rig.wait("an empty node", func() bool { return drained("a") })
	if got := strings.Count(rig.tasks(), "a remove"); got != len(services) {
		t.Errorf("drained after %d of %d removals", got, len(services))
	}
}
