package orchestrator_test

import (
	"context"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// A deploy of a tag records the tag on the deployment and leaves the service's configured branch alone.
func TestTagDeployKeepsTheServiceBranch(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "n1", Name: "n1", Role: "worker", IpAddress: "10.0.0.1", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "n1", Name: "app", Slug: "app", Type: "app", Repository: "https://example.com/r.git", Branch: "main", Ports: []int32{80}})
	if err != nil {
		t.Fatal(err)
	}
	dep, err := orch.TriggerDeployWithParams(ctx, srv.ID, "v1.2.3", "0123456789abcdef0123456789abcdef01234567")
	if err != nil {
		t.Fatal(err)
	}
	if dep.Branch != "v1.2.3" {
		t.Fatalf("the deployment must record the tag, got %q", dep.Branch)
	}
	got, _ := orch.Queries().GetServiceByID(ctx, srv.ID)
	if got.Branch != "main" {
		t.Fatalf("service branch was overwritten with %q", got.Branch)
	}
}

// A service cannot be created on a node that is not registered.
func TestCreateServiceRejectsAnUnknownNode(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	_, err := orch.CreateService(context.Background(), orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "ghost", Name: "a", Slug: "a", Type: "app", Image: "nginx"})
	if err == nil {
		t.Fatal("expected an error for an unknown node")
	}
	if nodes, _ := orch.Queries().ListNodes(context.Background()); len(nodes) != 0 {
		t.Fatalf("no phantom node may be created: %d", len(nodes))
	}
}
