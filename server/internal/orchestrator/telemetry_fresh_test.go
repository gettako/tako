package orchestrator

import (
	"testing"
	"time"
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
