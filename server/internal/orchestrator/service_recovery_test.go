package orchestrator_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func serviceStatus(t *testing.T, orch *orchestrator.Orchestrator, id string) string {
	t.Helper()
	s, err := orch.Queries().GetServiceByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s.Status
}

// A node going offline marks its services unhealthy; once it is back and the container reports, they must recover.
func TestServiceRecoversAfterNodeOfflineThenOnline(t *testing.T) {
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "recover.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "w1", Name: "w1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "p1", Name: "P", Slug: "p", Environment: "production", Tags: "[]"}); err != nil {
		t.Fatal(err)
	}
	for id, status := range map[string]string{"svc-web": "healthy", "svc-stopped": "stopped"} {
		if _, err := orch.Queries().CreateService(ctx, db.CreateServiceParams{
			ID: id, ProjectID: "p1", Name: id, Slug: id, Type: "app", Image: "nginx", Status: status, NodeID: "w1", Ports: "[80]", Replicas: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Node goes silent: the real liveness watcher marks it offline and its running service unhealthy.
	wctx, wcancel := context.WithCancel(ctx)
	orch.StartLivenessWatcher(wctx, 20*time.Millisecond, 0)
	deadline := time.Now().Add(3 * time.Second)
	for serviceStatus(t, orch, "svc-web") != "unhealthy" {
		if time.Now().After(deadline) {
			t.Fatal("service was not marked unhealthy after node went offline")
		}
		time.Sleep(20 * time.Millisecond)
	}
	wcancel()
	time.Sleep(60 * time.Millisecond)

	// Node is back but no container has reported yet: no evidence, stays unhealthy.
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "w1"}); err != nil {
		t.Fatal(err)
	}
	if got := serviceStatus(t, orch, "svc-web"); got != "unhealthy" {
		t.Fatalf("without container telemetry status must stay unhealthy, got %s", got)
	}

	// A container for another service must not revive this one.
	_, _ = orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "w1", Containers: []*takov1.ContainerTelemetry{{Name: "tako-app-other-1a2b3c4d", ServiceSlug: "other"}}})
	if got := serviceStatus(t, orch, "svc-web"); got != "unhealthy" {
		t.Fatalf("unrelated container must not recover the service, got %s", got)
	}

	// Its own container reports: healthy again; stopped services are never touched.
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "w1", Containers: []*takov1.ContainerTelemetry{{Name: "tako-app-svc-web-1a2b3c4d", ServiceId: "svc-web", ServiceSlug: "svc-web"}}}); err != nil {
		t.Fatal(err)
	}
	if got := serviceStatus(t, orch, "svc-web"); got != "healthy" {
		t.Fatalf("service must recover once its container reports, got %s", got)
	}
	if got := serviceStatus(t, orch, "svc-stopped"); got != "stopped" {
		t.Fatalf("stopped service must stay stopped, got %s", got)
	}
}
