package orchestrator

import (
	"context"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// healthRig checks the health of the move rig's service "web" at times the test picks.
type healthRig struct {
	*moveRig
	now time.Time
}

func newHealthRig(t *testing.T) *healthRig {
	return &healthRig{newMoveRig(t), time.Now().UTC().Truncate(time.Millisecond)}
}

// check reports the containers, if any, and runs one check.
func (r *healthRig) check(containers ...*takov1.ContainerTelemetry) {
	r.t.Helper()
	for _, c := range containers {
		c.ServiceSlug = "web"
		if c.State == "" {
			c.State = "running"
		}
	}
	r.orch.telemetry.RecordContainerSamples(containers)
	if len(containers) > 0 {
		for key, point := range r.orch.telemetry.latest {
			point.Timestamp = r.now
			r.orch.telemetry.latest[key] = point
		}
	}
	if err := r.orch.recordHealth(context.Background(), r.now); err != nil {
		r.t.Fatal(err)
	}
}

// restart forgets everything in memory, as a new process would.
func (r *healthRig) restart() { r.orch.health = healthRecorder{} }

func (r *healthRig) history() []HealthChange {
	r.t.Helper()
	changes, err := r.orch.HealthHistory(context.Background(), "s", r.now.Add(-HealthWindow))
	if err != nil {
		r.t.Fatal(err)
	}
	return changes
}

func (r *healthRig) states() string {
	r.t.Helper()
	var out []string
	for _, c := range r.history() {
		out = append(out, c.State)
	}
	return strings.Join(out, " ")
}

func (r *healthRig) expect(want string) {
	r.t.Helper()
	if got := r.states(); got != want {
		r.t.Fatalf("history = %q, want %q", got, want)
	}
}

func box(name string) *takov1.ContainerTelemetry {
	return &takov1.ContainerTelemetry{Name: "tako-app-web-" + name}
}

func TestHealthHistoryStoresChangesOnly(t *testing.T) {
	rig := newHealthRig(t)
	for range 5 {
		rig.check(box("1"))
	}
	rig.expect("running")

	// One of two containers is enough, and the entry names it.
	bad := box("2")
	bad.State, bad.FinishedAt, bad.ExitCode = "restarting", rig.now.Format(time.RFC3339Nano), 137
	rig.check(box("1"), bad)
	rig.check(box("1"), bad)
	rig.expect("running restarting")
	if last := rig.history()[1]; last.Detail != "tako-app-web-2 keeps restarting, exit code 137" || !last.At.Equal(rig.now) {
		t.Errorf("change = %+v", last)
	}
	if c, ok := rig.orch.CurrentHealth("s"); !ok || c.State != HealthRestarting {
		t.Errorf("current = %+v", c)
	}

	// Up for a moment between two crashes is not a recovery.
	bad.State, bad.RestartCount = "running", 7
	rig.check(box("1"), bad)
	rig.expect("running restarting")

	sick := box("1")
	sick.Health = "unhealthy"
	bad.FinishedAt = rig.now.Add(-healthSettle).Format(time.RFC3339Nano)
	rig.check(sick, bad)
	rig.check(box("1"), bad)
	rig.expect("running restarting unhealthy running")

	rig.exec(`INSERT INTO deployments (id, service_id, status) VALUES ('new', 's', 'building')`)
	rig.check()
	rig.exec(`UPDATE deployments SET status = 'failed' WHERE id = 'new'`)
	rig.exec(`UPDATE services SET status = 'error' WHERE id = 's'`)
	rig.check() // the previous deployment still serves
	rig.expect("running restarting unhealthy running deploying running")
	rig.exec(`UPDATE deployments SET status = 'superseded' WHERE id = 'old'`)
	rig.check()
	rig.exec(`UPDATE services SET status = 'stopped' WHERE id = 's'`)
	rig.check()
	rig.exec(`UPDATE services SET status = 'unhealthy' WHERE id = 's'`)
	rig.check()
	rig.expect("running restarting unhealthy running deploying running down stopped down")
	if last := rig.history()[8]; last.Detail != "Node alpha is offline" {
		t.Errorf("change = %+v", last)
	}
}

func TestHealthHistoryKeepsARestartBetweenTwoChecks(t *testing.T) {
	rig := newHealthRig(t)
	c := box("1")
	c.RestartCount = 4 // from before Tako looked
	rig.check(c)
	rig.expect("running")

	stopped, started := rig.now.Add(3*time.Second), rig.now.Add(5*time.Second)
	c.RestartCount, c.ExitCode = 1, 1
	c.FinishedAt, c.StartedAt = stopped.Format(time.RFC3339Nano), started.Format(time.RFC3339Nano)
	rig.now = rig.now.Add(10 * time.Second)
	rig.check(c) // a lower count is a new container
	rig.expect("running")
	c.RestartCount = 2
	rig.check(c)
	rig.check(c)
	rig.expect("running restarting running")
	if h := rig.history(); !h[1].At.Equal(stopped) || !h[2].At.Equal(started) || h[1].Detail != "The container restarted, exit code 1" {
		t.Errorf("history = %+v", h)
	}
}

func TestHealthHistoryWithoutReports(t *testing.T) {
	rig := newHealthRig(t)
	rig.check() // an agent that never reported is no proof of an outage
	rig.expect("running")

	rig.check(box("1"))
	rig.now = rig.now.Add(TelemetryFreshness + time.Second)
	rig.check()
	rig.expect("running down")
	rig.orch.telemetry = NewTelemetryStore()
	rig.check()
	rig.expect("running down")
	rig.check(box("1"))
	rig.expect("running down running")

	// A short restart of Tako leaves no trace. An outage is unknown time, not uptime.
	rig.restart()
	rig.now = rig.now.Add(healthGap)
	rig.check(box("1"))
	rig.expect("running down running")
	checked := rig.now
	rig.restart()
	rig.now = rig.now.Add(time.Hour)
	rig.check()
	if h := rig.history(); rig.states() != "running down running unknown running" && rig.states() != "running down running unknown down" || !h[3].At.Equal(checked) {
		t.Errorf("history = %+v", h)
	}
}

func TestHealthHistoryIsBounded(t *testing.T) {
	rig := newHealthRig(t)
	day := 24 * time.Hour
	rig.check(box("1"))
	rig.exec(`DELETE FROM service_health`)
	for _, c := range []struct {
		state string
		ago   time.Duration
	}{{"running", 30 * day}, {"down", 9 * day}, {"running", 8 * day}, {"down", 2 * day}, {"running", 2*day - time.Hour}} {
		rig.exec(`INSERT INTO service_health (service_id, state, at) VALUES ('s', ?, ?)`, c.state, rig.now.Add(-c.ago).UnixMilli())
	}
	rig.expect("running down running")
	if err := rig.orch.retention.pruneHealth(context.Background(), rig.now); err != nil {
		t.Fatal(err)
	}
	rig.expect("running down running")
	if got := rig.str("SELECT COUNT(*) FROM service_health"); got != "3" {
		t.Errorf("%s rows left", got)
	}
	rig.exec(`DELETE FROM services WHERE id = 's'`)
	rig.check()
	if _, ok := rig.orch.CurrentHealth("s"); ok || rig.str("SELECT COUNT(*) FROM service_health") != "0" {
		t.Error("the history outlived the service")
	}
}

func TestUptime(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	from := now.Add(-24 * time.Hour)
	at := func(state string, ago time.Duration) HealthChange {
		return HealthChange{State: state, At: now.Add(-ago)}
	}
	for name, c := range map[string]struct {
		changes []HealthChange
		want    float64
	}{
		"nothing recorded":  {nil, -1},
		"always up":         {[]HealthChange{at("running", 100*time.Hour)}, 100},
		"only the window":   {[]HealthChange{at("down", 100*time.Hour), at("running", 24*time.Hour)}, 100},
		"half":              {[]HealthChange{at("running", 24*time.Hour), at("restarting", 12*time.Hour)}, 50},
		"recorded recently": {[]HealthChange{at("running", 4*time.Hour), at("unhealthy", time.Hour)}, 75},
		"does not count":    {[]HealthChange{at("running", 20*time.Hour), at("stopped", 10*time.Hour), at("deploying", 5*time.Hour), at("unknown", 4*time.Hour)}, 100},
		"only stopped":      {[]HealthChange{at("stopped", 20*time.Hour)}, -1},
		"one second down":   {[]HealthChange{at("running", 24*time.Hour), at("down", time.Hour), at("running", time.Hour-time.Second)}, 99.99},
	} {
		got := Uptime(c.changes, from, now)
		if (got == nil) != (c.want < 0) || got != nil && *got != c.want {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}
