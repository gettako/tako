package orchestrator

import (
	"testing"
	"time"
)

func TestFuguUsageHistory(t *testing.T) {
	var h fuguUsageHistory
	start := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	use := func(cpu float64, mb int64) FuguUsage { return FuguUsage{CPUPercent: cpu, MemoryUsedMB: mb} }
	if got := h.list(start); got == nil || len(got) != 0 {
		t.Errorf("before any sample: %v", got)
	}
	h.add(start.Add(10*time.Second), map[string]FuguUsage{"crowdsec": use(1, 100)})
	h.add(start.Add(20*time.Second), map[string]FuguUsage{"crowdsec": use(90, 90), "fugu": use(5, 2)}) // a short rise
	h.add(start.Add(30*time.Second), map[string]FuguUsage{"crowdsec": use(2, 110), "fugu": use(1, 3)})
	h.add(start.Add(6*time.Minute), map[string]FuguUsage{"fugu": use(1, 1)})
	got := h.list(start.Add(6 * time.Minute))
	if len(got) != 2 || got[0] != (FuguUsagePoint{At: start, Fugu: use(5, 3), CrowdSec: use(90, 110)}) ||
		got[1] != (FuguUsagePoint{At: start.Add(5 * time.Minute), Fugu: use(1, 1)}) {
		t.Errorf("%+v", got)
	}
	got[0].Fugu = use(0, 0) // a copy
	if h.list(start)[0].Fugu != use(5, 3) {
		t.Error("the caller can change the history")
	}
	if got := h.list(start.Add(24*time.Hour + time.Minute)); len(got) != 1 {
		t.Errorf("after a day: %+v", got)
	}
}
