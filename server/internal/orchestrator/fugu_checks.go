package orchestrator

import (
	"slices"
	"sync"
	"time"
)

// fuguChecksWindow is how far back the times of checks go. They are kept in memory only.
const fuguChecksWindow = time.Hour

// FuguChecks is how long Fugu and CrowdSec took to check requests, the ones that passed included.
type FuguChecks struct {
	Count int64 `json:"count"`
	// Half of the checks, and 95 percent of them, took at most this long.
	P50Ms int `json:"p50Ms"`
	P95Ms int `json:"p95Ms"`
}

// fuguTimes counts checks by the milliseconds they took at most, as pairs.
type fuguTimes [][2]int64

type fuguCheckMinute struct {
	at    time.Time
	times fuguTimes
}

type fuguCheckHistory struct {
	mu       sync.Mutex
	services map[string][]fuguCheckMinute // by slug
}

// add leaves out a line that came before.
func (h *fuguCheckHistory) add(now time.Time, l fuguLine) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.services == nil {
		h.services = map[string][]fuguCheckMinute{}
	}
	for slug, minutes := range h.services {
		if minutes = slices.DeleteFunc(minutes, func(m fuguCheckMinute) bool { return now.Sub(m.at) > fuguChecksWindow }); len(minutes) == 0 {
			delete(h.services, slug)
		} else {
			h.services[slug] = minutes
		}
	}
	minutes := h.services[l.Service]
	if now.Sub(l.TS) > fuguChecksWindow || slices.ContainsFunc(minutes, func(m fuguCheckMinute) bool { return m.at.Equal(l.TS) }) {
		return
	}
	h.services[l.Service] = append(minutes, fuguCheckMinute{l.TS, l.TookMs})
}

func (h *fuguCheckHistory) of(now time.Time, slug string) *FuguChecks {
	h.mu.Lock()
	defer h.mu.Unlock()
	counts := map[int64]int64{}
	var out FuguChecks
	for _, m := range h.services[slug] {
		if now.Sub(m.at) > fuguChecksWindow {
			continue
		}
		for _, t := range m.times {
			if t[1] > 0 {
				counts[t[0]] += t[1]
				out.Count += t[1]
			}
		}
	}
	if out.Count == 0 {
		return nil
	}
	ends := make([]int64, 0, len(counts))
	for end := range counts {
		ends = append(ends, end)
	}
	slices.Sort(ends)
	within := func(percent int64) int {
		var seen int64
		for _, end := range ends {
			if seen += counts[end]; seen*100 >= out.Count*percent {
				return int(end)
			}
		}
		return int(ends[len(ends)-1])
	}
	out.P50Ms, out.P95Ms = within(50), within(95)
	return &out
}

// FuguCheckTimes says how long the checks of a service took in the last hour, or since this server
// started. It is nil without any, and with a Fugu that does not tell.
func (o *Orchestrator) FuguCheckTimes(nodeID, slug string) *FuguChecks {
	return o.fuguSync(nodeID).checks.of(time.Now(), slug)
}
