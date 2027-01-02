package orchestrator

import (
	"context"
	"fmt"
	"log"
	"math"
	"slices"
	"sync"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// Health states of a service. Unknown covers the time the master itself was not running.
const (
	HealthRunning     = "running"
	HealthRestarting  = "restarting"
	HealthUnhealthy   = "unhealthy"
	HealthDown        = "down"
	HealthStopped     = "stopped"
	HealthMaintenance = "maintenance"
	HealthDeploying   = "deploying"
	HealthUnknown     = "unknown"
)

const (
	// HealthWindow is how far back the health history of a service goes.
	HealthWindow = 7 * 24 * time.Hour
	// After a start the agents need time to report before a silent container means anything.
	healthGrace = 2 * time.Minute
	// A pause between checks longer than this is an outage of the master, not a restart.
	healthGap = 5 * time.Minute
	// Between two restarts a crashing container reads as running, so one that restarted healthLoop
	// times within healthSettle counts as restarting until it has stayed up that long.
	healthSettle = 5 * time.Minute
	healthLoop   = 3
	// Agents report every few seconds, and one that does not is offline after 15. So a container
	// that is missing for this long while its node reports does not run.
	healthMissing = 30 * time.Second
)

// HealthChange is the state a service went into, and when.
type HealthChange struct {
	State  string    `json:"state"`
	Detail string    `json:"detail,omitempty"`
	At     time.Time `json:"at"`
}

// healthRecorder remembers the last recorded state of every service, so a check only writes when
// something changed.
type healthRecorder struct {
	mu       sync.Mutex
	loaded   bool
	last     map[string]HealthChange
	restarts map[string]map[string]restartTrack // service ID -> container
}

// restartTrack tells a crash loop from a restart now and then. Docker counts restarts over the
// whole life of a container, so only the growth of the count says how often it restarts now.
type restartTrack struct {
	counts  []restartCount // changes within healthSettle, after the count before them
	looping bool
}

type restartCount struct {
	at    time.Time
	count int
}

// add takes what a container reports now. wasLooping is for a container not seen before: Tako may
// have restarted during its crash loop.
func (t restartTrack) add(c ContainerRuntime, wasLooping bool, now time.Time) restartTrack {
	switch {
	case len(t.counts) == 0:
		t = restartTrack{[]restartCount{{now, c.RestartCount}}, wasLooping && c.RestartCount >= healthLoop}
	case c.RestartCount < t.last(): // a new container
		t = restartTrack{counts: []restartCount{{now, c.RestartCount}}}
	case c.RestartCount > t.last():
		t.counts = append(t.counts, restartCount{now, c.RestartCount})
	}
	for len(t.counts) > 1 && now.Sub(t.counts[1].at) >= healthSettle {
		t.counts = t.counts[1:]
	}
	finished, err := time.Parse(time.RFC3339Nano, c.FinishedAt)
	t.looping = err == nil && now.Sub(finished) < healthSettle &&
		(t.looping || c.RestartCount-t.counts[0].count >= healthLoop)
	return t
}

func (t restartTrack) last() int { return t.counts[len(t.counts)-1].count }

// StartHealthRecorder records health changes of all services until ctx ends.
func (o *Orchestrator) StartHealthRecorder(ctx context.Context, interval time.Duration) {
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(healthGrace):
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := o.recordHealth(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
				log.Printf("[orchestrator] health history: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (o *Orchestrator) recordHealth(ctx context.Context, now time.Time) error {
	h := &o.health
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.loaded {
		if err := o.loadHealth(ctx, now); err != nil {
			return err
		}
		h.loaded = true
	}

	services, err := o.queries.ListAllServices(ctx)
	if err != nil {
		return err
	}
	deploying, err := o.serviceSet(ctx, `SELECT DISTINCT service_id FROM deployments
		WHERE status IN ('queued', 'building', 'deploying') AND move_to = '' AND created_at > datetime('now', ?)`, staleDeploymentWindow)
	if err != nil {
		return err
	}
	live, err := o.serviceSet(ctx, "SELECT DISTINCT service_id FROM deployments WHERE status = 'live'")
	if err != nil {
		return err
	}

	seen := make(map[string]bool, len(services))
	for _, srv := range services {
		seen[srv.ID] = true
		last := h.last[srv.ID]
		containers := o.GetServiceContainerRuntimes(srv.ID, srv.Slug)
		before := h.restarts[srv.ID]
		tracks := make(map[string]restartTrack, len(containers))
		for _, c := range containers {
			tracks[c.Name] = before[c.Name].add(c, last.State == HealthRestarting, now)
		}
		h.restarts[srv.ID] = tracks
		next := o.serviceHealth(ctx, srv, last, containers, tracks, deploying[srv.ID], live[srv.ID], now)

		// A restart that was over before this check still happened. Containers restart in any order
		// and at the same time, while the history is one line: sort the outages and join the
		// ones that overlap.
		var outages []outage
		for _, c := range containers {
			track, known := before[c.Name]
			if !known || c.RestartCount <= track.last() || last.State != HealthRunning || next.State != HealthRunning {
				continue
			}
			stopped, errStop := time.Parse(time.RFC3339Nano, c.FinishedAt)
			started, errStart := time.Parse(time.RFC3339Nano, c.StartedAt)
			if errStop != nil || errStart != nil || !stopped.After(last.At) || !started.After(stopped) || started.After(now) {
				continue
			}
			outages = append(outages, outage{stopped, started, containerDetail(c, containers, "restarted")})
		}
		for _, out := range joinOutages(outages) {
			for _, change := range []HealthChange{{HealthRestarting, out.detail, out.from}, {HealthRunning, "", out.to}} {
				if err := o.saveHealth(ctx, srv.ID, change); err != nil {
					return err
				}
				last = h.last[srv.ID]
			}
		}

		if next.State != "" && next.State != last.State {
			next.At = now
			if err := o.saveHealth(ctx, srv.ID, next); err != nil {
				return err
			}
		} else if next.State != "" && next.Detail != last.Detail {
			next.At = last.At
			if _, err := o.db.ExecContext(ctx, "UPDATE service_health SET detail = ? WHERE id = (SELECT MAX(id) FROM service_health WHERE service_id = ?)", next.Detail, srv.ID); err != nil {
				return err
			}
			h.last[srv.ID] = next
		}
	}
	for id := range h.last {
		if !seen[id] {
			delete(h.last, id)
		}
	}
	for id := range h.restarts {
		if !seen[id] {
			delete(h.restarts, id)
		}
	}
	_, err = o.db.ExecContext(ctx, "INSERT INTO service_health_clock (id, checked_at) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET checked_at = excluded.checked_at", now.UnixMilli())
	return err
}

// outage is the time a container was down during a restart.
type outage struct {
	from, to time.Time
	detail   string
}

// joinOutages returns the outages in time order, with overlapping ones joined into one.
func joinOutages(all []outage) []outage {
	slices.SortStableFunc(all, func(a, b outage) int { return a.from.Compare(b.from) })
	var out []outage
	for _, next := range all {
		if n := len(out); n > 0 && !next.from.After(out[n-1].to) {
			if next.to.After(out[n-1].to) {
				out[n-1].to = next.to
			}
			continue
		}
		out = append(out, next)
	}
	return out
}

// loadHealth reads the last state of every service. If nothing was checked for a while, the time
// since the last check becomes unknown.
func (o *Orchestrator) loadHealth(ctx context.Context, now time.Time) error {
	h := &o.health
	h.last, h.restarts = map[string]HealthChange{}, map[string]map[string]restartTrack{}
	rows, err := o.db.QueryContext(ctx, "SELECT service_id, state, detail, at FROM service_health WHERE id IN (SELECT MAX(id) FROM service_health GROUP BY service_id)")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var c HealthChange
		var at int64
		if err := rows.Scan(&id, &c.State, &c.Detail, &at); err != nil {
			rows.Close()
			return err
		}
		c.At = time.UnixMilli(at).UTC()
		h.last[id] = c
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	var checked int64
	_ = o.db.QueryRowContext(ctx, "SELECT checked_at FROM service_health_clock").Scan(&checked)
	since := time.UnixMilli(checked).UTC()
	if checked == 0 || now.Sub(since) <= healthGap {
		return nil
	}
	for id, last := range h.last {
		if last.State == HealthStopped || last.State == HealthUnknown {
			continue
		}
		if err := o.saveHealth(ctx, id, HealthChange{HealthUnknown, "Tako was not running", since}); err != nil {
			return err
		}
	}
	return nil
}

func (o *Orchestrator) saveHealth(ctx context.Context, serviceID string, c HealthChange) error {
	if _, err := o.db.ExecContext(ctx, "INSERT INTO service_health (service_id, state, detail, at) VALUES (?, ?, ?, ?)", serviceID, c.State, c.Detail, c.At.UnixMilli()); err != nil {
		return err
	}
	o.health.last[serviceID] = c
	o.serviceChanged(serviceID)
	return nil
}

func (o *Orchestrator) serviceSet(ctx context.Context, query string, args ...any) (map[string]bool, error) {
	rows, err := o.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// serviceHealth is the state of a service right now, or an empty state when there is nothing to
// say about it yet.
func (o *Orchestrator) serviceHealth(ctx context.Context, srv db.Service, last HealthChange, containers []ContainerRuntime, restarts map[string]restartTrack, deploying, live bool, now time.Time) HealthChange {
	// A deploy or an offline node changes the status, but visitors still get the maintenance page.
	maintenance := srv.Status == "maintenance" || srv.MaintenanceMode != 0
	switch {
	case srv.Status == "stopped":
		return HealthChange{State: HealthStopped}
	case srv.Status == "unhealthy" && !maintenance: // only ever set when the node stopped reporting
		return HealthChange{State: HealthDown, Detail: fmt.Sprintf("Node %s is offline", o.nodeName(ctx, srv.NodeID))}
	case deploying:
		return HealthChange{State: HealthDeploying}
	case maintenance:
		return HealthChange{State: HealthMaintenance}
	}
	if srv.Type == TypeExternal {
		return o.ExternalHealth(srv.ID)
	}
	switch srv.Status {
	case "healthy", "live", "running":
	case "error", "failed":
		if !live {
			return HealthChange{State: HealthDown, Detail: "The last deploy failed"}
		}
		// The previous deployment still serves.
	default:
		return HealthChange{}
	}

	latest, known := o.telemetry.GetLatest(srv.ID, srv.Slug)
	if !known {
		// Not every service reports containers. One that was down stays so until it does.
		if last.State == HealthDown {
			return HealthChange{State: HealthDown, Detail: "No container is running"}
		}
		return HealthChange{State: HealthRunning}
	}
	if now.Sub(latest.Timestamp) > healthMissing {
		return HealthChange{State: HealthDown, Detail: "No container is running"}
	}
	for _, c := range containers {
		if c.State == "restarting" || restarts[c.Name].looping {
			return HealthChange{State: HealthRestarting, Detail: containerDetail(c, containers, "keeps restarting")}
		}
	}
	for _, c := range containers {
		if c.Health == "unhealthy" {
			return HealthChange{State: HealthUnhealthy, Detail: containerDetail(c, containers, "fails its health check")}
		}
	}
	return HealthChange{State: HealthRunning}
}

// containerDetail says what happened to a container, by name when the service has several.
func containerDetail(c ContainerRuntime, all []ContainerRuntime, what string) string {
	subject := "The container"
	if len(all) > 1 {
		subject = c.Name
	}
	if what != "fails its health check" && c.FinishedAt != "" {
		return fmt.Sprintf("%s %s, exit code %d", subject, what, c.ExitCode)
	}
	return subject + " " + what
}

// CurrentHealth returns the last recorded state of a service.
func (o *Orchestrator) CurrentHealth(serviceID string) (HealthChange, bool) {
	o.health.mu.Lock()
	defer o.health.mu.Unlock()
	c, ok := o.health.last[serviceID]
	return c, ok
}

// HealthHistory returns the changes since from, oldest first. The first one is the state the
// service was already in at that time, if it was known.
func (o *Orchestrator) HealthHistory(ctx context.Context, serviceID string, from time.Time) ([]HealthChange, error) {
	rows, err := o.db.QueryContext(ctx, `SELECT state, detail, at FROM service_health WHERE service_id = ?1 AND id >=
		COALESCE((SELECT id FROM service_health WHERE service_id = ?1 AND at <= ?2 ORDER BY id DESC LIMIT 1), 0) ORDER BY id`,
		serviceID, from.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HealthChange{}
	for rows.Next() {
		var c HealthChange
		var at int64
		if err := rows.Scan(&c.State, &c.Detail, &at); err != nil {
			return nil, err
		}
		c.At = time.UnixMilli(at).UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// Uptime is the percentage of the time between from and now that a service was running, out of the
// time it should have been. Time spent stopped, in maintenance, deploying or unknown does not count.
// It returns nil when nothing counts.
func Uptime(changes []HealthChange, from, now time.Time) *float64 {
	var up, down time.Duration
	for i, c := range changes {
		start, end := c.At, now
		if start.Before(from) {
			start = from
		}
		if i+1 < len(changes) {
			end = changes[i+1].At
		}
		if !end.After(start) {
			continue
		}
		switch c.State {
		case HealthRunning:
			up += end.Sub(start)
		case HealthRestarting, HealthUnhealthy, HealthDown:
			down += end.Sub(start)
		}
	}
	if up+down == 0 {
		return nil
	}
	// Rounded down, so that 100 means no downtime at all.
	percent := math.Floor(float64(up)/float64(up+down)*10000) / 100
	return &percent
}

// pruneHealth drops changes from before the window, except the last one of each service: it is the
// state the window starts with.
func (c *RetentionCleaner) pruneHealth(ctx context.Context, now time.Time) error {
	cutoff := now.Add(-HealthWindow).UnixMilli()
	_, err := c.db.ExecContext(ctx, `DELETE FROM service_health WHERE at < ?1 AND id NOT IN
		(SELECT MAX(id) FROM service_health WHERE at < ?1 GROUP BY service_id)`, cutoff)
	return err
}
