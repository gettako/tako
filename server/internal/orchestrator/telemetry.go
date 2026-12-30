package orchestrator

import (
	"sort"
	"strings"
	"sync"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func normalizeTelemetryKey(raw string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "/"))
}

// extractSlugCandidatesFromContainerName derives possible service slugs from a Docker
// container name such as "/tako-app-my-svc-9c7028d1" or "tako-app-my-svc-9c7028d1-r0".
func extractSlugCandidatesFromContainerName(name string) []string {
	clean := normalizeTelemetryKey(name)
	if !strings.HasPrefix(clean, "tako-app-") {
		return nil
	}
	rest := strings.TrimPrefix(clean, "tako-app-")
	if rest == "" {
		return nil
	}
	out := []string{rest}

	// Strip optional replica suffix "-r<digits>"
	if idx := strings.LastIndex(rest, "-r"); idx > 0 {
		suffix := rest[idx+2:]
		allDigits := len(suffix) > 0
		for _, ch := range suffix {
			if ch < '0' || ch > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			rest = rest[:idx]
			out = append(out, rest)
		}
	}

	// Strip trailing revision hash / tag suffix ("-9c7028d1", "-live", "-latest", "-preview")
	if idx := strings.LastIndex(rest, "-"); idx > 0 {
		tail := rest[idx+1:]
		isHex := len(tail) >= 7
		if isHex {
			for _, ch := range tail {
				if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
					isHex = false
					break
				}
			}
		}
		if isHex || tail == "live" || tail == "latest" || tail == "preview" {
			out = append(out, rest[:idx])
		}
	}
	return out
}

// ServiceTelemetryPoint is the CPU, RAM, network and disk use of a service at one moment, summed
// over its containers.
type ServiceTelemetryPoint struct {
	Timestamp      time.Time `json:"timestamp"`
	CPUPercent     float64   `json:"cpuPercent"`
	MemoryUsedMB   int64     `json:"memoryUsedMb"`
	MemoryLimitMB  int64     `json:"memoryLimitMb"`
	NetworkRxKBps  float64   `json:"networkRxKbps"`
	NetworkTxKBps  float64   `json:"networkTxKbps"`
	DiskReadBytes  int64     `json:"diskReadBytes"`
	DiskWriteBytes int64     `json:"diskWriteBytes"`
	// State and Health are the Docker container state and health status, empty from older agents.
	State  string `json:"state,omitempty"`
	Health string `json:"health,omitempty"`
	// Containers is how many running containers the sums cover. A restarting one uses nothing.
	Containers int `json:"-"`
}

// ContainerRuntime is what Docker inspect says about one container: how often it was restarted and
// how its last run ended. ExitCode, FinishedAt and OOMKilled describe that last exit and are zero
// until the container has exited once.
type ContainerRuntime struct {
	Name         string `json:"name"`
	State        string `json:"state,omitempty"`
	Health       string `json:"health,omitempty"`
	RestartCount int    `json:"restartCount"`
	ExitCode     int    `json:"exitCode"`
	StartedAt    string `json:"startedAt,omitempty"`
	FinishedAt   string `json:"finishedAt,omitempty"`
	OOMKilled    bool   `json:"oomKilled"`
	// StableHost and PublishedPorts are where the container can be reached, as the agent found it.
	StableHost     string   `json:"-"`
	PublishedPorts []string `json:"-"`
	// ComposeService is the service of the compose file this container runs, ExposedPorts where it
	// listens.
	ComposeService      string    `json:"-"`
	ComposeRouteDomains []string  `json:"-"`
	ExposedPorts        []int32   `json:"-"`
	seen                time.Time `json:"-"`
}

// Troubled reports a container that is restarting or failing its health check.
func (p ServiceTelemetryPoint) Troubled() bool {
	return p.State == "restarting" || p.Health == "unhealthy"
}

// TelemetryWindow is how far back the metrics of a service go. They are only kept in memory.
const TelemetryWindow = 15 * time.Minute

// TelemetryStore caches real-time container metrics and a rolling window of history for dashboard charts.
type TelemetryStore struct {
	mu      sync.RWMutex
	latest  map[string]ServiceTelemetryPoint
	history map[string][]ServiceTelemetryPoint
	// runtime holds the latest ContainerRuntime of every container of a service, by service key and
	// container name. latest only has their sums.
	runtime       map[string]map[string]ContainerRuntime
	composeByNode map[string]composeRuntimeSample
}

type composeRuntimeSample struct {
	seen     time.Time
	services map[string][]ContainerRuntime
}

// NewTelemetryStore constructs an initialized TelemetryStore.
func NewTelemetryStore() *TelemetryStore {
	return &TelemetryStore{
		latest:        make(map[string]ServiceTelemetryPoint),
		history:       make(map[string][]ServiceTelemetryPoint),
		runtime:       make(map[string]map[string]ContainerRuntime),
		composeByNode: make(map[string]composeRuntimeSample),
	}
}

// RecordContainerSamples takes the container metrics of one heartbeat, and sets the latest point and
// appends to the rolling history of each service. A service runs on one node, so one heartbeat has
// all its containers.
func (t *TelemetryStore) RecordContainerSamples(containers []*takov1.ContainerTelemetry) {
	t.recordContainerSamples("", containers)
}

func (t *TelemetryStore) recordContainerSamples(nodeID string, containers []*takov1.ContainerTelemetry) {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now().UTC()
	var compose map[string][]ContainerRuntime
	if nodeID != "" {
		compose = make(map[string][]ContainerRuntime)
	}
	totals := make(map[string]ServiceTelemetryPoint)
	for _, c := range containers {
		pt := ServiceTelemetryPoint{
			Timestamp:      now,
			CPUPercent:     c.GetCpuPercent(),
			MemoryUsedMB:   c.GetMemoryUsedMb(),
			MemoryLimitMB:  c.GetMemoryLimitMb(),
			NetworkRxKBps:  c.GetNetworkRxKbps(),
			NetworkTxKBps:  c.GetNetworkTxKbps(),
			DiskReadBytes:  c.GetDiskReadBytes(),
			DiskWriteBytes: c.GetDiskWriteBytes(),
			State:          c.GetState(),
			Health:         c.GetHealth(),
		}

		keys := make(map[string]struct{})
		if k := normalizeTelemetryKey(c.GetServiceId()); k != "" {
			keys[k] = struct{}{}
		}
		if k := normalizeTelemetryKey(c.GetServiceSlug()); k != "" {
			keys[k] = struct{}{}
		}
		if k := normalizeTelemetryKey(c.GetName()); k != "" {
			keys[k] = struct{}{}
			for _, cand := range extractSlugCandidatesFromContainerName(k) {
				if cand != "" {
					keys[cand] = struct{}{}
				}
			}
		}

		rt := ContainerRuntime{
			Name:                strings.TrimPrefix(c.GetName(), "/"),
			State:               c.GetState(),
			Health:              c.GetHealth(),
			RestartCount:        int(c.GetRestartCount()),
			ExitCode:            int(c.GetExitCode()),
			StartedAt:           c.GetStartedAt(),
			FinishedAt:          c.GetFinishedAt(),
			OOMKilled:           c.GetOomKilled(),
			StableHost:          c.GetStableHost(),
			PublishedPorts:      c.GetPublishedPorts(),
			ComposeService:      c.GetComposeService(),
			ComposeRouteDomains: c.GetComposeRouteDomains(),
			ExposedPorts:        c.GetExposedPorts(),
			seen:                now,
		}
		if slug := normalizeTelemetryKey(c.GetServiceSlug()); compose != nil && slug != "" && rt.ComposeService != "" {
			compose[slug] = append(compose[slug], rt)
		}

		for k := range keys {
			if rt.Name != "" {
				byName := t.runtime[k]
				if byName == nil {
					byName = make(map[string]ContainerRuntime)
					t.runtime[k] = byName
				}
				for name, old := range byName {
					if now.Sub(old.seen) > TelemetryFreshness {
						delete(byName, name) // a replaced container must not linger
					}
				}
				byName[rt.Name] = rt
			}
			totals[k] = totals[k].add(pt)
		}
	}
	if nodeID != "" {
		if len(compose) == 0 {
			delete(t.composeByNode, nodeID)
		} else {
			t.composeByNode[nodeID] = composeRuntimeSample{seen: now, services: compose}
		}
	}
	for k, total := range totals {
		t.latest[k] = total
		if total.Containers == 0 {
			// No stats while restarting: keep zeros out of the charts.
			continue
		}
		hist := append(t.history[k], total)
		for now.Sub(hist[0].Timestamp) > TelemetryWindow {
			hist = hist[1:]
		}
		t.history[k] = hist
	}
}

func (t *TelemetryStore) composeRuntimes(node, slug string) []ContainerRuntime {
	t.mu.RLock()
	defer t.mu.RUnlock()
	sample, ok := t.composeByNode[node]
	if !ok || time.Since(sample.seen) > TelemetryFreshness {
		return nil
	}
	return sample.services[normalizeTelemetryKey(slug)]
}

// add returns the sum of p and the sample of one more container. A troubled container is not hidden
// by a healthy one.
func (p ServiceTelemetryPoint) add(c ServiceTelemetryPoint) ServiceTelemetryPoint {
	if p.Timestamp.IsZero() || (c.Troubled() && !p.Troubled()) {
		p.State, p.Health = c.State, c.Health
	}
	p.Timestamp = c.Timestamp
	p.CPUPercent += c.CPUPercent
	p.MemoryUsedMB += c.MemoryUsedMB
	p.MemoryLimitMB += c.MemoryLimitMB
	p.NetworkRxKBps += c.NetworkRxKBps
	p.NetworkTxKBps += c.NetworkTxKBps
	p.DiskReadBytes += c.DiskReadBytes
	p.DiskWriteBytes += c.DiskWriteBytes
	if c.State != "restarting" {
		p.Containers++
	}
	return p
}

// GetLatest retrieves the most recently sampled telemetry point for a service,
// matching by serviceID, serviceSlug, or tako-app-<slug> container name (case-insensitive).
func (t *TelemetryStore) GetLatest(serviceID, serviceSlug string) (ServiceTelemetryPoint, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	if idKey := normalizeTelemetryKey(serviceID); idKey != "" {
		if pt, ok := t.latest[idKey]; ok {
			return pt, true
		}
	}
	if slugKey := normalizeTelemetryKey(serviceSlug); slugKey != "" {
		if pt, ok := t.latest[slugKey]; ok {
			return pt, true
		}
		containerExact := "tako-app-" + slugKey
		if pt, ok := t.latest[containerExact]; ok {
			return pt, true
		}
		containerPrefix := containerExact + "-"
		var best ServiceTelemetryPoint
		found := false
		for k, pt := range t.latest {
			if strings.HasPrefix(k, containerPrefix) {
				if !found || pt.Timestamp.After(best.Timestamp) {
					best = pt
					found = true
				}
			}
		}
		if found {
			return best, true
		}
	}
	return ServiceTelemetryPoint{}, false
}

// GetContainerRuntimes returns the containers of a service that reported within TelemetryFreshness,
// by name, matching on service id or slug.
func (t *TelemetryStore) GetContainerRuntimes(serviceID, serviceSlug string) []ContainerRuntime {
	t.mu.RLock()
	defer t.mu.RUnlock()

	for _, key := range []string{normalizeTelemetryKey(serviceID), normalizeTelemetryKey(serviceSlug)} {
		var out []ContainerRuntime
		for _, rt := range t.runtime[key] {
			if time.Since(rt.seen) <= TelemetryFreshness {
				out = append(out, rt)
			}
		}
		if len(out) > 0 {
			sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
			return out
		}
	}
	return nil
}

// GetHistory returns the samples of a service within TelemetryWindow, or since the server started.
func (t *TelemetryStore) GetHistory(serviceID, serviceSlug string) []ServiceTelemetryPoint {
	t.mu.RLock()
	defer t.mu.RUnlock()

	lookup := func(key string) []ServiceTelemetryPoint {
		if key == "" {
			return nil
		}
		if hist, ok := t.history[key]; ok && len(hist) > 0 {
			res := make([]ServiceTelemetryPoint, len(hist))
			copy(res, hist)
			return res
		}
		return nil
	}

	if hist := lookup(normalizeTelemetryKey(serviceID)); hist != nil {
		return hist
	}
	if slugKey := normalizeTelemetryKey(serviceSlug); slugKey != "" {
		if hist := lookup(slugKey); hist != nil {
			return hist
		}
		containerExact := "tako-app-" + slugKey
		if hist := lookup(containerExact); hist != nil {
			return hist
		}
		containerPrefix := containerExact + "-"
		var best []ServiceTelemetryPoint
		for k, hist := range t.history {
			if strings.HasPrefix(k, containerPrefix) && len(hist) > len(best) {
				best = hist
			}
		}
		if len(best) > 0 {
			res := make([]ServiceTelemetryPoint, len(best))
			copy(res, best)
			return res
		}
	}
	return nil
}

// PruneStale purges telemetry series that have not received any sample in olderThan duration.
func (t *TelemetryStore) PruneStale(olderThan time.Duration) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	cutoff := time.Now().UTC().Add(-olderThan)
	pruned := 0
	for k, pt := range t.latest {
		if pt.Timestamp.Before(cutoff) {
			delete(t.latest, k)
			delete(t.history, k)
			delete(t.runtime, k)
			pruned++
		}
	}
	for node, sample := range t.composeByNode {
		if sample.seen.Before(cutoff) {
			delete(t.composeByNode, node)
		}
	}
	return pruned
}
