package orchestrator_test

import (
	"context"
	"encoding/json"
	"strings"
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

// Regression test for #243: an interrupted Compose deployment was never resolved.
func TestReconcile_ComposeDeployment(t *testing.T) {
	state := func(name, state string) *takov1.DeploymentContainerState {
		return &takov1.DeploymentContainerState{DeploymentId: "dep-interrupted", ContainerName: name, State: state, Routed: true}
	}
	cases := []struct {
		name, want, log string
		oldAgent        bool
		containers      []*takov1.DeploymentContainerState
	}{
		{name: "up", want: "live", containers: []*takov1.DeploymentContainerState{state("web", "running"), state("db", "running"), state("migrate", "completed")}},
		{name: "one container down", want: "failed", log: "container db is exited", containers: []*takov1.DeploymentContainerState{state("web", "running"), state("db", "exited")}},
		{name: "not finished by the agent", want: "failed", log: "the agent did not finish it"},
		{name: "an agent that does not report stacks", want: "deploying", oldAgent: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orch, srv, depID, cleanup := setupInterrupted(t, "deploying")
			defer cleanup()
			ctx := context.Background()
			if _, err := orch.DB().Exec(`UPDATE services SET type = 'compose', compose_file = 'services: {web: {image: web}}' WHERE id = ?`, srv.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := orch.DB().Exec(`UPDATE deployments SET steps = '[{"name":"Clone","status":"success"},{"name":"Deploy","status":"running","startedAt":"2026-01-01T00:00:00Z"}]' WHERE id = ?`, depID); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{
					NodeId: "worker-1", ReportsDeployments: true, ReportsComposeDeployments: !tc.oldAgent, DeploymentContainers: tc.containers,
				}); err != nil {
					t.Fatal(err)
				}
			}
			dep, err := orch.Queries().GetDeploymentByID(ctx, depID)
			if err != nil {
				t.Fatal(err)
			}
			if dep.Status != tc.want || !strings.Contains(dep.Logs, tc.log) {
				t.Fatalf("status = %s, want %s; logs = %q", dep.Status, tc.want, dep.Logs)
			}
			if tc.oldAgent {
				return
			}
			var steps []orchestrator.DeploymentStepJSON
			if err := json.Unmarshal([]byte(dep.Steps), &steps); err != nil {
				t.Fatal(err)
			}
			if !dep.FinishedAt.Valid || len(steps) != 2 || steps[0].Name != "Clone" || steps[1].Status == "running" || steps[1].DurationMS == 0 {
				t.Errorf("finished = %v, steps = %+v", dep.FinishedAt, steps)
			}
		})
	}
}
