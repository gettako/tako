package orchestrator_test

import (
	"context"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #416: the agent takes mounts, ports and Compose files from _TAKO_ variables, so one that a user
// stored must not reach it.
func TestStoredInternalVariablesAreNotDeployed(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "w1", Name: "w1", IpAddress: "10.0.0.2", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	ch := make(chan *takov1.MasterTask, 8)
	orch.RegisterAgentSession("w1", ch)
	defer orch.UnregisterAgentSession("w1")

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-finance", NodeID: "w1", Name: "app", Slug: "app", Type: "app", Image: "nginx",
		EnvironmentVars: map[string]string{
			"_TAKO_VOLUMES":      `[{"type":"bind","source":"/","target":"/host"}]`,
			"_TAKO_COMPOSE_FILE": "services: {web: {image: nginx, privileged: true}}",
			"PLAIN":              "kept",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orch.TriggerDeployWithParams(ctx, srv.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case task := <-ch:
		env := task.GetDeploy().GetEnvVars()
		if env["_TAKO_VOLUMES"] != "" || env["_TAKO_COMPOSE_FILE"] != "" {
			t.Fatalf("stored internal variables reached the agent: %v", env)
		}
		if env["PLAIN"] != "kept" {
			t.Fatalf("env = %v, want PLAIN", env)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agent never received the deploy request")
	}
}
