package api

import (
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
)

// Samples keep their own timestamps; gaps and old times are not filled with the latest numbers.
func TestBucketTelemetryUsesRealSamples(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	at := func(ago time.Duration, mem int64) orchestrator.ServiceTelemetryPoint {
		return orchestrator.ServiceTelemetryPoint{Timestamp: now.Add(-ago), MemoryUsedMB: mem}
	}
	hist := []orchestrator.ServiceTelemetryPoint{
		at(3*time.Hour, 1),     // outside a 1h window
		at(10*time.Minute, 10), // two samples in the same 30s step: the later one wins
		at(10*time.Minute-5*time.Second, 11),
		at(2*time.Minute, 20),
		at(5*time.Second, 30),
	}
	got := bucketTelemetry(hist, now, time.Hour, 30*time.Second)
	if len(got) != 3 {
		t.Fatalf("want 3 real samples, got %d: %+v", len(got), got)
	}
	if got[0].MemoryUsedMB != 11 || got[1].MemoryUsedMB != 20 || got[2].MemoryUsedMB != 30 {
		t.Fatalf("wrong samples: %+v", got)
	}
	for _, p := range got {
		if p.Timestamp.Before(now.Add(-time.Hour)) {
			t.Fatalf("a sample outside the window: %v", p.Timestamp)
		}
	}
	if len(bucketTelemetry(nil, now, time.Hour, 30*time.Second)) != 0 {
		t.Fatal("no samples, no points")
	}
}
