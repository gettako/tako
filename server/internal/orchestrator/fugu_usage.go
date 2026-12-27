package orchestrator

import (
	"slices"
	"sync"
	"time"
)

// The use of Fugu and CrowdSec is kept in memory for a day. Each point has the highest figures of
// its five minutes, so a short rise is not averaged away.
const (
	fuguUsageWindow = 24 * time.Hour
	fuguUsageStep   = 5 * time.Minute
)

// FuguUsagePoint is the most both containers used in a few minutes.
type FuguUsagePoint struct {
	At       time.Time `json:"at"`
	Fugu     FuguUsage `json:"fugu"`
	CrowdSec FuguUsage `json:"crowdsec"`
}

type fuguUsageHistory struct {
	mu     sync.Mutex
	points []FuguUsagePoint
}

func (h *fuguUsageHistory) add(now time.Time, usage map[string]FuguUsage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	at := now.UTC().Truncate(fuguUsageStep)
	if n := len(h.points); n == 0 || h.points[n-1].At.Before(at) {
		h.points = append(h.points, FuguUsagePoint{At: at})
	}
	last := &h.points[len(h.points)-1]
	last.Fugu.raise(usage["fugu"])
	last.CrowdSec.raise(usage["crowdsec"])
	h.trim(now)
}

func (h *fuguUsageHistory) list(now time.Time) []FuguUsagePoint {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.trim(now)
	return append([]FuguUsagePoint{}, h.points...)
}

func (h *fuguUsageHistory) trim(now time.Time) {
	h.points = slices.DeleteFunc(h.points, func(p FuguUsagePoint) bool { return now.Sub(p.At) > fuguUsageWindow })
}

func (u *FuguUsage) raise(to FuguUsage) {
	u.CPUPercent = max(u.CPUPercent, to.CPUPercent)
	u.MemoryUsedMB = max(u.MemoryUsedMB, to.MemoryUsedMB)
}

// FuguUsageHistory returns what Fugu and CrowdSec used on a node in the last day, or since the
// server started. Oldest first.
func (o *Orchestrator) FuguUsageHistory(nodeID string) []FuguUsagePoint {
	return o.fuguSync(nodeID).history.list(time.Now())
}
