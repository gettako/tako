package orchestrator

import (
	"context"
	"slices"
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

// #295: the reason can change while the service stays down.
func TestHealthHistoryKeepsTheReasonCurrent(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		rig := newHealthRig(t)
		rig.check(box("1"))
		rig.exec(`UPDATE services SET status = 'unhealthy' WHERE id = 's'`)
		rig.now = rig.now.Add(TelemetryFreshness + time.Second)
		rig.check()
		down := rig.history()[1]
		if down.Detail != "Node alpha is offline" {
			t.Fatalf("change = %+v", down)
		}
		if restarted {
			rig.restart()
			rig.orch.telemetry = NewTelemetryStore()
		}
		rig.exec(`UPDATE services SET status = 'healthy' WHERE id = 's'`) // the node is back, the container is not
		rig.now = rig.now.Add(time.Minute)
		rig.check()
		rig.expect("running down")
		if last := rig.history()[1]; last.Detail != "No container is running" || !last.At.Equal(down.At) {
			t.Errorf("restarted %v: change = %+v, down since %v", restarted, last, down.At)
		}
		if c, _ := rig.orch.CurrentHealth("s"); c.Detail != "No container is running" {
			t.Errorf("restarted %v: current = %+v", restarted, c)
		}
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

// restarted is a container that exited at stopped and was back a second later.
func restarted(c *takov1.ContainerTelemetry, stopped time.Time, exitCode int32) {
	c.RestartCount++
	c.ExitCode = exitCode
	c.FinishedAt = stopped.Format(time.RFC3339Nano)
	c.StartedAt = stopped.Add(time.Second).Format(time.RFC3339Nano)
}

func TestHealthHistoryHourlyWorkerRestart(t *testing.T) {
	rig := newHealthRig(t)
	from := rig.now
	worker := box("worker-1")
	worker.RestartCount = 119
	rig.check(box("app-1"), worker)
	for range 5 {
		rig.now = rig.now.Add(time.Hour)
		restarted(worker, rig.now.Add(-5*time.Second), 0)
		for range 40 {
			rig.check(box("app-1"), worker)
			rig.now = rig.now.Add(10 * time.Second)
		}
	}
	rig.expect("running" + strings.Repeat(" restarting running", 5))
	if d := rig.history()[1].Detail; d != "tako-app-web-worker-1 restarted, exit code 0" {
		t.Errorf("detail = %q", d)
	}
	if up := Uptime(rig.history(), from, rig.now); up == nil || *up < 99.9 {
		t.Errorf("uptime = %v", *up)
	}

	// Tako starting right after such a restart is no reason to call it a loop.
	rig.restart()
	restarted(worker, rig.now.Add(-5*time.Second), 0)
	rig.check(box("app-1"), worker)
	rig.expect("running" + strings.Repeat(" restarting running", 5))
}

func TestHealthHistoryCrashLoop(t *testing.T) {
	rig := newHealthRig(t)
	c := box("1")
	rig.check(c)
	crash := func(times int) {
		for range times {
			rig.now = rig.now.Add(10 * time.Second)
			restarted(c, rig.now.Add(-3*time.Second), 1)
			rig.check(c)
		}
	}
	current := func(want string) {
		t.Helper()
		if got, _ := rig.orch.CurrentHealth("s"); got.State != want {
			t.Fatalf("state = %+v, want %s", got, want)
		}
	}
	crash(3)
	current(HealthRestarting)
	before := rig.states()
	crash(60)
	rig.restart() // Tako restarts in the middle of it
	crash(3)
	rig.expect(before)

	rig.now = rig.now.Add(healthSettle - 10*time.Second) // up for all but 7 seconds of it
	rig.check(c)
	current(HealthRestarting)
	rig.now = rig.now.Add(10 * time.Second)
	rig.check(c)
	current(HealthRunning)

	// The next single restart is not part of that loop.
	rig.now = rig.now.Add(time.Hour)
	restarted(c, rig.now.Add(-3*time.Second), 0)
	rig.check(c)
	current(HealthRunning)
}

// #726: a container that is gone from the reports of its node was only down after 90 seconds, so an
// outage of three minutes was too short for a status page.
func TestHealthHistorySeesAStoppedContainerSoon(t *testing.T) {
	rig := newHealthRig(t)
	rig.check(box("1"))
	rig.now = rig.now.Add(20 * time.Second) // a few missed heartbeats are no outage
	rig.check()
	rig.expect("running")
	rig.now = rig.now.Add(20 * time.Second)
	rig.check()
	rig.expect("running down")
	rig.check(box("1"))
	rig.expect("running down running")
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

func TestJoinOutages(t *testing.T) {
	at := func(minute int) time.Time { return time.Date(2026, 12, 22, 10, minute, 0, 0, time.UTC) }
	got := joinOutages([]outage{
		{at(10), at(11), "late"},
		{at(0), at(5), "long"},
		{at(1), at(2), "inside"},
		{at(4), at(7), "overlapping"},
	})
	want := []outage{{at(0), at(7), "long"}, {at(10), at(11), "late"}}
	if !slices.Equal(got, want) {
		t.Fatalf("joined = %v, want %v", got, want)
	}
}

// #279: maintenance is a state of its own, whatever the container does meanwhile.
func TestHealthHistoryRecordsMaintenance(t *testing.T) {
	rig := newHealthRig(t)
	step := func(sql string, containers ...*takov1.ContainerTelemetry) {
		t.Helper()
		rig.now = rig.now.Add(time.Minute)
		if sql != "" {
			rig.exec(sql)
		}
		rig.check(containers...)
	}
	rig.check(box("1"))
	step(`UPDATE services SET status = 'maintenance', maintenance_mode = 1 WHERE id = 's'`, box("1"))
	step("") // the container died
	rig.expect("running maintenance")
	if up := Uptime(rig.history(), rig.now.Add(-time.Hour), rig.now.Add(time.Hour)); up == nil || *up != 100 {
		t.Errorf("uptime = %v, want maintenance left out", up)
	}

	step(`INSERT INTO deployments (id, service_id, status) VALUES ('new', 's', 'building')`)
	step(`UPDATE deployments SET status = 'live' WHERE id = 'new'`)
	step(`UPDATE services SET status = 'healthy' WHERE id = 's'`, box("1")) // what a finished deploy leaves
	rig.expect("running maintenance deploying maintenance")
	step(`UPDATE services SET status = 'unhealthy' WHERE id = 's'`) // its node went offline
	rig.expect("running maintenance deploying maintenance")
	step(`UPDATE services SET status = 'healthy', maintenance_mode = 0 WHERE id = 's'`, box("1"))
	rig.expect("running maintenance deploying maintenance running")
}
