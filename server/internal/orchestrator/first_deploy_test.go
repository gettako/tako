package orchestrator

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"

	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
)

// created is a new service on node a, next to the running "web".
func (r *moveRig) created() db.Service {
	r.t.Helper()
	srv, err := r.orch.CreateService(context.Background(), CreateServiceParams{
		ProjectID: "p", NodeID: "a", Name: "Fresh", Slug: "fresh", Type: "image", Image: "nginx:1", Domains: []string{"fresh.test"},
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return *srv
}

func (r *moveRig) statusOf(id string) string {
	return r.str(`SELECT status FROM services WHERE id = ?`, id)
}

// #397: create registers the service; only a deploy reaches the node.
func TestCreatedServiceHasNoContainerUntilItsFirstDeploy(t *testing.T) {
	rig := newMoveRig(t)
	rig.deploy = live
	srv := rig.created()
	if got := rig.statusOf(srv.ID); got != StatusNotDeployed {
		t.Fatalf("status after create = %s", got)
	}
	if n := rig.str(`SELECT COUNT(*) FROM deployments WHERE service_id = ?`, srv.ID); n != "0" || rig.tasks() != "" {
		t.Fatalf("create made %s deployments and sent %q to the agent", n, rig.tasks())
	}
	if waiting, err := rig.orch.AwaitsFirstDeploy(context.Background(), srv); err != nil || !waiting {
		t.Fatalf("awaits first deploy = %v, %v", waiting, err)
	}
	if _, err := rig.orch.TriggerDeploy(context.Background(), srv.ID); err != nil {
		t.Fatal(err)
	}
	rig.wait("the first deploy did not make it healthy", func() bool { return rig.statusOf(srv.ID) == "healthy" })
}

// #397: a failed first deploy is an attempt a person made, so the state ends there too.
func TestFailedFirstDeployIsAnError(t *testing.T) {
	rig := newMoveRig(t)
	rig.deploy = broken
	srv := rig.created()
	if _, err := rig.orch.TriggerDeploy(context.Background(), srv.ID); err != nil {
		t.Fatal(err)
	}
	rig.wait("the failed deploy left no error", func() bool { return rig.statusOf(srv.ID) == "error" })
}

// #397: an offline node says nothing about a service that was never on it.
func TestOfflineNodeLeavesUndeployedServicesAlone(t *testing.T) {
	rig := newMoveRig(t)
	srv := rig.created()
	rig.exec(`UPDATE nodes SET status = 'offline' WHERE id = 'a'`)
	if _, err := rig.orch.queries.MarkServicesUnhealthyByNode(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.orch.queries.MarkServicesUnhealthyForOfflineNodes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fresh, web := rig.statusOf(srv.ID), rig.statusOf("s"); fresh != StatusNotDeployed || web != "unhealthy" {
		t.Fatalf("undeployed = %s, deployed = %s", fresh, web)
	}
}

// #397: the target node changes freely until the first deploy, and never after it.
func TestTargetNodeChangesOnlyBeforeTheFirstDeploy(t *testing.T) {
	ctx := context.Background()
	rig := newMoveRig(t)
	srv := rig.created()
	if err := rig.orch.ChangeTargetNode(ctx, srv, rig.node("b")); err != nil {
		t.Fatal(err)
	}
	if got := rig.str(`SELECT node_id FROM services WHERE id = ?`, srv.ID); got != "b" || rig.tasks() != "" {
		t.Fatalf("node = %s, tasks = %q", got, rig.tasks())
	}

	web, err := rig.orch.queries.GetServiceByID(ctx, "s")
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.orch.ChangeTargetNode(ctx, web, rig.node("b")); !errors.Is(err, ErrAlreadyDeployed) {
		t.Errorf("changing the node of a deployed service = %v", err)
	}

	srv.NodeID = "b"
	rig.exec(`UPDATE nodes SET draining = 1 WHERE id = 'a'`)
	if err := rig.orch.ChangeTargetNode(ctx, srv, rig.node("a")); !errors.Is(err, ErrNodeDraining) {
		t.Errorf("draining target = %v", err)
	}
	rig.exec(`UPDATE nodes SET draining = 0`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, status) VALUES ('x', 'q', 'a', 'Fresh', 'fresh', 'image', 'healthy')`)
	if err := rig.orch.ChangeTargetNode(ctx, srv, rig.node("a")); !errors.Is(err, ErrSlugTaken) {
		t.Errorf("taken name = %v", err)
	}
	rig.exec(`DELETE FROM services WHERE id = 'x'`)

	// Its first deploy is under way: the row still says not deployed, but the node is decided.
	if _, err := rig.orch.TriggerDeploy(ctx, srv.ID); err != nil {
		t.Fatal(err)
	}
	if err := rig.orch.ChangeTargetNode(ctx, srv, rig.node("a")); !errors.Is(err, ErrAlreadyDeployed) {
		t.Errorf("change during the first deploy = %v", err)
	}
	if waiting, err := rig.orch.AwaitsFirstDeploy(ctx, srv); err != nil || waiting {
		t.Errorf("awaits first deploy while it runs = %v, %v", waiting, err)
	}
}

// #397: a cancelled first deploy may have created a container on the old node.
func TestTargetNodeChangeCleansUpACancelledDeploy(t *testing.T) {
	rig := newMoveRig(t)
	srv := rig.created()
	rig.exec(`INSERT INTO deployments (id, service_id, status) VALUES ('gone', ?, 'cancelled')`, srv.ID)
	if err := rig.orch.ChangeTargetNode(context.Background(), srv, rig.node("b")); err != nil {
		t.Fatal(err)
	}
	if got := rig.tasks(); got != "a remove" {
		t.Fatalf("tasks = %q", got)
	}
}

// #397: the upgrade renames only services that never ran.
func TestMigrationKeepsDeployedServicesAsTheyAre(t *testing.T) {
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "tako.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := store.Migrate(database); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(database, "migrations", 33); err != nil {
		t.Fatal(err)
	}
	mustExec(t, database, `INSERT INTO projects (id, name, slug) VALUES ('p', 'p', 'p')`)
	mustExec(t, database, `INSERT INTO nodes (id, name, ip_address) VALUES ('a', 'a', '10.0.0.1')`)
	for id, status := range map[string]string{"never": "stopped", "stopped": "stopped", "running": "healthy", "failed": "error", "skipped": "stopped"} {
		mustExec(t, database, `INSERT INTO services (id, project_id, node_id, name, slug, type, status) VALUES (?1, 'p', 'a', ?1, ?1, 'image', ?2)`, id, status)
	}
	mustExec(t, database, `INSERT INTO deployments (id, service_id, status) VALUES ('1', 'stopped', 'live'), ('2', 'running', 'live'), ('3', 'failed', 'failed'), ('4', 'skipped', 'skipped')`)
	if err := store.Migrate(database); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"never": StatusNotDeployed, "skipped": StatusNotDeployed, "stopped": "stopped", "running": "healthy", "failed": "error"}
	for id, status := range want {
		var got string
		if err := database.QueryRow(`SELECT status FROM services WHERE id = ?`, id).Scan(&got); err != nil || got != status {
			t.Errorf("%s = %s (%v), want %s", id, got, err, status)
		}
	}
}

func mustExec(t *testing.T, database *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := database.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}
