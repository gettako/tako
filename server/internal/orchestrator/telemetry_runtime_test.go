package orchestrator

import (
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestContainerRuntimesKeepEveryContainerOfAService(t *testing.T) {
	ts := NewTelemetryStore()
	ts.RecordContainerSamples([]*takov1.ContainerTelemetry{
		{Name: "tako-app-shop-web-1", ServiceId: "svc1", ServiceSlug: "shop", State: "running", RestartCount: 0},
		{Name: "tako-app-shop-worker-1", ServiceId: "svc1", ServiceSlug: "shop", State: "restarting", RestartCount: 7,
			ExitCode: 137, OomKilled: true, StartedAt: "2026-12-21T10:00:05Z", FinishedAt: "2026-12-21T10:00:00Z"},
	})
	got := ts.GetContainerRuntimes("svc1", "shop")
	if len(got) != 2 {
		t.Fatalf("want both containers, got %+v", got)
	}
	w := got[1]
	if w.Name != "tako-app-shop-worker-1" || w.RestartCount != 7 || w.ExitCode != 137 || !w.OOMKilled || w.FinishedAt == "" {
		t.Fatalf("worker: %+v", w)
	}
	if got[0].RestartCount != 0 || got[0].OOMKilled {
		t.Fatalf("web: %+v", got[0])
	}
}

func TestContainerRuntimesDropAReplacedContainer(t *testing.T) {
	ts := NewTelemetryStore()
	ts.RecordContainerSamples([]*takov1.ContainerTelemetry{{Name: "tako-app-shop-old", ServiceId: "svc1", ServiceSlug: "shop"}})
	ts.mu.Lock()
	old := ts.runtime["svc1"]["tako-app-shop-old"]
	old.seen = time.Now().Add(-2 * TelemetryFreshness)
	ts.runtime["svc1"]["tako-app-shop-old"] = old
	ts.mu.Unlock()

	ts.RecordContainerSamples([]*takov1.ContainerTelemetry{{Name: "tako-app-shop-new", ServiceId: "svc1", ServiceSlug: "shop"}})
	got := ts.GetContainerRuntimes("svc1", "shop")
	if len(got) != 1 || got[0].Name != "tako-app-shop-new" {
		t.Fatalf("want only the new container, got %+v", got)
	}
	if len(ts.runtime["svc1"]) != 1 {
		t.Fatalf("the stale entry should be gone, have %d", len(ts.runtime["svc1"]))
	}
}
