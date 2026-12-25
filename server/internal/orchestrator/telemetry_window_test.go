package orchestrator

import (
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #422: the history was cut at 300 samples, so its length depended on the interval of the agent.
func TestServiceHistoryCoversItsWindow(t *testing.T) {
	store := NewTelemetryStore()
	sample := []*takov1.ContainerTelemetry{{ServiceSlug: "web", State: "running", CpuPercent: 1}}
	for range 900 { // one per second for 15 minutes
		store.RecordContainerSamples(sample)
	}
	if n := len(store.GetHistory("", "web")); n != 900 {
		t.Errorf("kept %d of 900 samples", n)
	}
	for i := range store.history["web"][:500] {
		store.history["web"][i].Timestamp = time.Now().Add(-TelemetryWindow - time.Second)
	}
	store.RecordContainerSamples(sample)
	if n := len(store.GetHistory("", "web")); n != 401 {
		t.Errorf("kept %d samples, want the 401 of the last 15 minutes", n)
	}
}
