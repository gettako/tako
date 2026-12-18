package orchestrator_test

import (
	"context"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// After an agent restart marks a node's services unhealthy, Compose services come back as soon as
// their containers report, although the agent guesses their slug wrong from the container name.
func TestComposeServicesRecoverAfterAnAgentRestart(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()
	if _, err := orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "n1", Name: "n1", Role: "worker", IpAddress: "10.0.0.1", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	mk := func(slug string) string {
		s, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "n1", Name: slug, Slug: slug, Type: "compose", Image: "x", Ports: []int32{80}})
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	v4, short, backend, mobiq := mk("siopen-v4"), mk("siopen"), mk("mobiq-backend"), mk("mobiq")
	for _, id := range []string{v4, short, backend, mobiq} {
		if err := orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: id, Status: "unhealthy"}); err != nil {
			t.Fatal(err)
		}
	}

	// What the agent really sends for them: its slug guess is wrong, and there are no service labels.
	_, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "n1", Containers: []*takov1.ContainerTelemetry{
		{Name: "tako-app-siopen-v4-app-1", ServiceSlug: "siopen-v4-app"},
		{Name: "tako-app-mobiq-backend", ServiceSlug: "mobiq"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	status := func(id string) string {
		s, _ := orch.Queries().GetServiceByID(ctx, id)
		return s.Status
	}
	if got := status(v4); got != "healthy" {
		t.Fatalf("siopen-v4 must recover, got %q", got)
	}
	if got := status(backend); got != "healthy" {
		t.Fatalf("mobiq-backend must recover, got %q", got)
	}
	// A service with a shorter slug that shares a prefix has no container reporting: still down.
	if got := status(short); got != "unhealthy" {
		t.Fatalf("siopen must stay unhealthy, got %q", got)
	}
	// The agent's wrong guess "mobiq" for mobiq-backend's container must not revive the unrelated
	// service of that name.
	if got := status(mobiq); got != "unhealthy" {
		t.Fatalf("mobiq must stay unhealthy, got %q", got)
	}
	// A labeled container is trusted by its service id.
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "n1", Containers: []*takov1.ContainerTelemetry{{Name: "tako-app-mobiq", ServiceId: mobiq, ServiceSlug: "mobiq"}}}); err != nil {
		t.Fatal(err)
	}
	if got := status(mobiq); got != "healthy" {
		t.Fatalf("a labeled container recovers its service, got %q", got)
	}
}
