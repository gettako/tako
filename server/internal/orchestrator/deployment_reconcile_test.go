package orchestrator_test

import (
	"context"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func setupInterrupted(t *testing.T, status string) (*orchestrator.Orchestrator, *db.Service, string, func()) {
	t.Helper()
	orch, _, cleanup := setupTestOrchestrator(t)
	ctx := context.Background()
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "worker-1", Name: "w", IpAddress: "10.0.0.2", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-x", NodeID: "worker-1", Name: "Web", Slug: "web", Type: "app", Branch: "main", Ports: []int32{8080},
	})
	if err != nil {
		t.Fatal(err)
	}
	depID := "dep-interrupted"
	if _, err := orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{
		ID: depID, ServiceID: srv.ID, Status: status, Steps: "[]",
	}); err != nil {
		t.Fatal(err)
	}
	return orch, srv, depID, cleanup
}

func heartbeat(t *testing.T, orch *orchestrator.Orchestrator, active []string, cs ...*takov1.DeploymentContainerState) {
	t.Helper()
	if _, err := orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{
		NodeId: "worker-1", ReportsDeployments: true, ActiveDeploymentIds: active, DeploymentContainers: cs,
	}); err != nil {
		t.Fatal(err)
	}
}

func status(t *testing.T, orch *orchestrator.Orchestrator, depID string) string {
	t.Helper()
	d, err := orch.Queries().GetDeploymentByID(context.Background(), depID)
	if err != nil {
		t.Fatal(err)
	}
	return d.Status
}

func container(state, health string, routed bool) *takov1.DeploymentContainerState {
	return &takov1.DeploymentContainerState{DeploymentId: "dep-interrupted", ContainerName: "tako-app-web-x", State: state, Health: health, Routed: routed}
}

func TestReconcile_InterruptedDeploymentBecomesLive(t *testing.T) {
	orch, srv, depID, cleanup := setupInterrupted(t, "deploying")
	defer cleanup()

	for i := 0; i < 2; i++ {
		heartbeat(t, orch, nil, container("running", "healthy", true))
		if got := status(t, orch, depID); got != "deploying" {
			t.Fatalf("heartbeat %d: resolved too early: %s", i+1, got)
		}
	}
	heartbeat(t, orch, nil, container("running", "healthy", true))
	if got := status(t, orch, depID); got != "live" {
		t.Fatalf("expected live, got %s", got)
	}
	s, _ := orch.Queries().GetServiceByID(context.Background(), srv.ID)
	if s.Status != "healthy" {
		t.Fatalf("service status = %s, want healthy", s.Status)
	}
}

func TestReconcile_InterruptedDeploymentFails(t *testing.T) {
	orch, _, depID, cleanup := setupInterrupted(t, "building")
	defer cleanup()
	for i := 0; i < 3; i++ {
		heartbeat(t, orch, nil) // the agent restarted: no executor, no containers
	}
	if got := status(t, orch, depID); got != "failed" {
		t.Fatalf("expected failed, got %s", got)
	}
}

func TestReconcile_NeverTouchesActiveDeployment(t *testing.T) {
	orch, _, depID, cleanup := setupInterrupted(t, "building")
	defer cleanup()
	for i := 0; i < 10; i++ {
		heartbeat(t, orch, []string{depID})
	}
	if got := status(t, orch, depID); got != "building" {
		t.Fatalf("a deployment the agent still runs must stay %q, got %s", "building", got)
	}
}

func TestReconcile_OldAgentIsNeverReconciled(t *testing.T) {
	orch, _, depID, cleanup := setupInterrupted(t, "building")
	defer cleanup()
	for i := 0; i < 10; i++ {
		// reports_deployments is false: an agent that predates this field.
		if _, err := orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: "worker-1"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := status(t, orch, depID); got != "building" {
		t.Fatalf("old agents must not be reconciled, got %s", got)
	}
}
