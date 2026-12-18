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
