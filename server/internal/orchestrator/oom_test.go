package orchestrator_test

import (
	"context"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// An OOM kill reported by the agent is recorded once, audited, and summarised for the service.
func TestOOMKillIsRecordedOnce(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()

	if _, err := orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "n1", Name: "n1", Role: "worker", IpAddress: "10.0.0.1", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "n1", Name: "web", Slug: "web", Type: "app", Image: "nginx", Ports: []int32{80}})
	if err != nil {
		t.Fatal(err)
	}

	beat := func(name string, ts int64) {
		t.Helper()
		_, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "n1", ContainerEvents: []*takov1.ContainerEvent{{ContainerName: name, Kind: "oom", Timestamp: ts}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Unix()
	beat("tako-app-web", now)
	beat("tako-app-web", now) // the same event again, as after a retried heartbeat
	beat("tako-app-web-r2", now+5)
	beat("tako-app-ghost", now) // no such service on the node

	s := orch.OOMSummaries(ctx)[srv.ID]
	if s.Kills != 2 {
		t.Fatalf("want 2 kills (one duplicate ignored), got %d", s.Kills)
	}
	if want := time.Unix(now+5, 0).UTC(); !s.Last.Equal(want) {
		t.Fatalf("last kill = %v, want %v", s.Last, want)
	}
	if len(orch.OOMSummaries(ctx)) != 1 {
		t.Fatalf("a container with no service must not be recorded: %v", orch.OOMSummaries(ctx))
	}
	logs, _ := orch.Queries().ListAuditLogs(ctx, db.ListAuditLogsParams{Limit: 50})
	n := 0
	for _, l := range logs {
		if l.Action == "service_oom_killed" && l.TargetID == srv.ID {
			n++
			if l.ActorID != "system" {
				t.Fatalf("an OOM kill is not an admin action: actor %q", l.ActorID)
			}
		}
	}
	if n != 2 {
		t.Fatalf("want 2 audit entries, got %d", n)
	}
}

// #719: the names of Compose containers end in the Compose service and an index, or are the user's own.
func TestOOMKillOfAComposeContainer(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()
	if _, err := orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "n1", Name: "n1", Role: "worker", IpAddress: "10.0.0.1", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, slug := range []string{"shop", "shop-api"} {
		srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "n1", Name: slug, Slug: slug, Type: "app", Image: "nginx", Ports: []int32{80}})
		if err != nil {
			t.Fatal(err)
		}
		ids[slug] = srv.ID
	}
	for i, c := range []struct{ container, slug string }{
		{"tako-app-shop-web-1", "shop"},
		{"tako-app-shop-api-web-1", "shop-api"},
		{"my-worker", "shop-api"}, // container_name in the Compose file
	} {
		before := orch.OOMSummaries(ctx)[ids[c.slug]].Kills
		if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{
			NodeId:          "n1",
			Containers:      []*takov1.ContainerTelemetry{{Name: "my-worker", ServiceSlug: "shop-api", ComposeService: "worker"}},
			ContainerEvents: []*takov1.ContainerEvent{{ContainerName: c.container, Kind: "oom", Timestamp: time.Now().Unix() + int64(i)}},
		}); err != nil {
			t.Fatal(err)
		}
		if got := orch.OOMSummaries(ctx)[ids[c.slug]].Kills; got != before+1 {
			t.Errorf("%s: %d kills of %s, want %d", c.container, got, c.slug, before+1)
		}
	}
}
