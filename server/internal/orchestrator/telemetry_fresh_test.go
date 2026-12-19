package orchestrator

import (
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// A sample from a container that is gone must stop being served as current.
func TestLatestServiceTelemetryIgnoresStaleSamples(t *testing.T) {
	store := NewTelemetryStore()
	o := &Orchestrator{telemetry: store}
	store.latest["web"] = ServiceTelemetryPoint{Timestamp: time.Now().UTC(), MemoryUsedMB: 100}
	if _, ok := o.GetLatestServiceTelemetry("", "web"); !ok {
		t.Fatal("a fresh sample must be served")
	}
	store.latest["web"] = ServiceTelemetryPoint{Timestamp: time.Now().UTC().Add(-TelemetryFreshness - time.Second), MemoryUsedMB: 100}
	if _, ok := o.GetLatestServiceTelemetry("", "web"); ok {
		t.Fatal("a stale sample must not be served as current")
	}
}

func TestTelemetryKeepsRestartingStateOutOfHistory(t *testing.T) {
	store := NewTelemetryStore()
	store.RecordContainerSamples([]*takov1.ContainerTelemetry{
		{ServiceId: "svc-1", Name: "tako-app-web-aaaaaaaa", CpuPercent: 5, State: "running"},
		{ServiceId: "svc-1", Name: "tako-app-web-aaaaaaaa-r1", State: "restarting"},
	})
	pt, ok := store.GetLatest("svc-1", "web")
	if !ok || pt.State != "restarting" || !pt.Troubled() {
		t.Fatalf("a restarting replica must not be hidden by a running one: %+v", pt)
	}
	if h := store.GetHistory("svc-1", "web"); len(h) != 1 || h[0].CPUPercent != 5 {
		t.Fatalf("restarting container must not add a zero sample: %+v", h)
	}
}
