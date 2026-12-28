package orchestrator_test

import (
	"context"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

const testComposeYAML = "services:\n  web:\n    image: nginx:alpine\n"

// deployedDockerfile deploys the service through a fake agent and returns the dockerfile field
// that the agent received in the deploy request.
func deployedDockerfile(t *testing.T, orch *orchestrator.Orchestrator, serviceID string, ch chan *takov1.MasterTask, sess *orchestrator.AgentSession) string {
	t.Helper()
	dep, err := orch.TriggerDeployWithParams(context.Background(), serviceID, "main", "")
	if err != nil {
		t.Fatalf("TriggerDeployWithParams: %v", err)
	}
	var req *takov1.DeployRequest
	select {
	case task := <-ch:
		req = task.GetDeploy()
	case <-time.After(5 * time.Second):
		t.Fatal("agent never received the deploy request")
	}
	if req == nil {
		t.Fatal("first task was not a deploy request")
	}
	for _, c := range []*takov1.DeployLogChunk{
		{Step: "Clone", Message: "HEAD commit 8643699: msg (by dev)"},
		{Step: "Live", Message: "serving"},
	} {
		sess.HandleResult(&takov1.AgentTaskResult{TaskId: req.GetDeploymentId(), Result: &takov1.AgentTaskResult_DeployLog{DeployLog: c}})
	}
	waitStatus(t, orch, dep.ID, "live")
	return req.GetDockerfile()
}

func TestComposeServiceDockerfileField(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()

	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "w1", Name: "w1", IpAddress: "10.0.0.2", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	ch := make(chan *takov1.MasterTask, 8)
	sess := orch.RegisterAgentSession("w1", ch)
	defer orch.UnregisterAgentSession("w1")

	repo := "https://example.invalid/demo.git"
	create := func(name string, p orchestrator.CreateServiceParams) string {
		t.Helper()
		p.ProjectID, p.NodeID, p.Name, p.Slug, p.Branch, p.Repository = "proj-finance", "w1", name, name, "main", repo
		srv, err := orch.CreateService(ctx, p)
		if err != nil {
			t.Fatalf("CreateService %s: %v", name, err)
		}
		return srv.ID
	}
	stored := func(id string) string {
		t.Helper()
		srv, err := orch.Queries().GetServiceByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return srv.Dockerfile
	}

	t.Run("new compose service without a path leaves the field empty", func(t *testing.T) {
		id := create("compose-new", orchestrator.CreateServiceParams{Type: "docker-compose", ComposeFile: testComposeYAML})
		if got := stored(id); got != "" {
			t.Fatalf("stored dockerfile = %q, want empty so the agent auto-detects the compose file", got)
		}
		if got := deployedDockerfile(t, orch, id, ch, sess); got != "" {
			t.Fatalf("agent received dockerfile %q, want empty", got)
		}
	})

	t.Run("compose service created before the fix is treated as unset", func(t *testing.T) {
		id := create("compose-legacy", orchestrator.CreateServiceParams{Type: "docker-compose", ComposeFile: testComposeYAML})
		if _, err := orch.DB().ExecContext(ctx, "UPDATE services SET dockerfile = 'Dockerfile' WHERE id = ?", id); err != nil {
			t.Fatal(err)
		}
		if got := deployedDockerfile(t, orch, id, ch, sess); got != "" {
			t.Fatalf("agent received dockerfile %q for a legacy compose service, want empty", got)
		}
	})

	// The API reference names the type docker_compose (#551).
	t.Run("docker_compose is a compose service", func(t *testing.T) {
		id := create("compose-underscore", orchestrator.CreateServiceParams{Type: "docker_compose", ComposeFile: testComposeYAML})
		if got := stored(id); got != "" {
			t.Fatalf("stored dockerfile = %q, want empty", got)
		}
		if got := deployedDockerfile(t, orch, id, ch, sess); got != "" {
			t.Fatalf("agent received dockerfile %q, want empty", got)
		}
	})

	t.Run("a stored docker_compose service is treated as compose", func(t *testing.T) {
		id := create("compose-stored", orchestrator.CreateServiceParams{Type: "compose", ComposeFile: testComposeYAML})
		if _, err := orch.DB().ExecContext(ctx, "UPDATE services SET type = 'docker_compose', dockerfile = 'Dockerfile' WHERE id = ?", id); err != nil {
			t.Fatal(err)
		}
		srv, err := orch.Queries().GetServiceByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !orchestrator.IsCompose(srv) {
			t.Fatal("not recognised as compose")
		}
		if got := deployedDockerfile(t, orch, id, ch, sess); got != "" {
			t.Fatalf("agent received dockerfile %q, want empty", got)
		}
	})

	t.Run("compose service with an explicit path keeps it", func(t *testing.T) {
		id := create("compose-explicit", orchestrator.CreateServiceParams{Type: "compose", ComposeFile: testComposeYAML, Dockerfile: "deploy/stack.yml"})
		if got := deployedDockerfile(t, orch, id, ch, sess); got != "deploy/stack.yml" {
			t.Fatalf("agent received dockerfile %q, want deploy/stack.yml", got)
		}
	})

	t.Run("dockerfile service without a path still builds Dockerfile", func(t *testing.T) {
		id := create("app-default", orchestrator.CreateServiceParams{Type: "app", Ports: []int32{8080}})
		if got := stored(id); got != "Dockerfile" {
			t.Fatalf("stored dockerfile = %q, want Dockerfile", got)
		}
		if got := deployedDockerfile(t, orch, id, ch, sess); got != "Dockerfile" {
			t.Fatalf("agent received dockerfile %q, want Dockerfile", got)
		}
	})

	t.Run("dockerfile service with a custom path keeps it", func(t *testing.T) {
		id := create("app-custom", orchestrator.CreateServiceParams{Type: "app", Ports: []int32{8080}, Dockerfile: "build/Dockerfile.prod"})
		if got := deployedDockerfile(t, orch, id, ch, sess); got != "build/Dockerfile.prod" {
			t.Fatalf("agent received dockerfile %q, want build/Dockerfile.prod", got)
		}
	})
}

func TestUpdateServiceComposePathCanBeCleared(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()

	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "w1", Name: "w1", IpAddress: "10.0.0.2", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	set := func(id, value string) {
		t.Helper()
		if _, err := orch.UpdateService(ctx, id, orchestrator.UpdateServiceParams{Dockerfile: &value}); err != nil {
			t.Fatalf("UpdateService: %v", err)
		}
	}
	stored := func(id string) string {
		t.Helper()
		srv, err := orch.Queries().GetServiceByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return srv.Dockerfile
	}

	compose, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "proj-finance", NodeID: "w1", Name: "c", Slug: "c", Type: "compose", ComposeFile: testComposeYAML})
	if err != nil {
		t.Fatal(err)
	}
	set(compose.ID, "deploy/stack.yml")
	if got := stored(compose.ID); got != "deploy/stack.yml" {
		t.Fatalf("compose path = %q, want deploy/stack.yml", got)
	}
	set(compose.ID, "")
	if got := stored(compose.ID); got != "" {
		t.Fatalf("compose path = %q after clearing, want empty", got)
	}

	app, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "proj-finance", NodeID: "w1", Name: "a", Slug: "a", Type: "app", Ports: []int32{8080}})
	if err != nil {
		t.Fatal(err)
	}
	set(app.ID, "")
	if got := stored(app.ID); got != "Dockerfile" {
		t.Fatalf("dockerfile service path = %q after an empty update, want Dockerfile", got)
	}
}
