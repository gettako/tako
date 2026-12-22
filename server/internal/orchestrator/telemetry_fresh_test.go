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

// A stack used to show whichever of its containers was reported last.
func TestServiceTelemetryIsTheSumOfItsContainers(t *testing.T) {
	stack := []*takov1.ContainerTelemetry{
		{ServiceSlug: "shop", Name: "tako-app-shop-web-1", State: "running", CpuPercent: 10, MemoryUsedMb: 300, MemoryLimitMb: 512, NetworkRxKbps: 1, DiskReadBytes: 5},
		{ServiceSlug: "shop", Name: "tako-app-shop-db-1", State: "running", CpuPercent: 2.5, MemoryUsedMb: 80, MemoryLimitMb: 512, NetworkRxKbps: 2, DiskReadBytes: 6},
		{ServiceSlug: "shop", Name: "tako-app-shop-job-1", State: "restarting"},
	}
	store := NewTelemetryStore()
	for range 3 {
		store.RecordContainerSamples(stack)
		stack = append(stack[1:], stack[0])
		pt, ok := store.GetLatest("", "shop")
		if !ok || pt.CPUPercent != 12.5 || pt.MemoryUsedMB != 380 || pt.MemoryLimitMB != 1024 || pt.NetworkRxKBps != 3 || pt.DiskReadBytes != 11 || pt.Containers != 2 || pt.State != "restarting" {
			t.Fatalf("latest = %+v", pt)
		}
	}
	if h := store.GetHistory("", "shop"); len(h) != 3 || h[0].MemoryUsedMB != 380 {
		t.Fatalf("one point per heartbeat expected: %+v", h)
	}

	store.RecordContainerSamples([]*takov1.ContainerTelemetry{{ServiceSlug: "shop", Name: "tako-app-shop-web-1", State: "restarting"}})
	if h := store.GetHistory("", "shop"); len(h) != 3 {
		t.Fatal("a stack that is only restarting must not add zeros to the charts")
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
