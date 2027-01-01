package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"

	"gettako.dev/tako/internal/events"
)

type alertRig struct {
	*snapshotRig
	now    time.Time
	titles []string
	refuse bool

	hookURL string
}

func newAlertRig(t *testing.T) *alertRig {
	rig := &alertRig{snapshotRig: newSnapshotRig(t), now: time.Now().UTC()}
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rig.refuse {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var msg struct{ Content string }
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &msg)
		rig.titles = append(rig.titles, msg.Content)
	}))
	t.Cleanup(hook.Close)
	rig.hookURL = hook.URL
	rig.set("platform_settings", map[string]any{"notificationsEnabled": true, "webhookUrl": hook.URL})
	rig.exec(`DELETE FROM nodes`)
	rig.exec(`INSERT INTO nodes (id, name, ip_address, status, disk_total_gb, disk_used_gb, memory_total_mb, memory_used_mb) VALUES ('n1', 'alpha', '10.0.0.1', 'online', 100, 50, 1000, 500)`)
	return rig
}

func (r *alertRig) exec(q string, args ...any) {
	r.t.Helper()
	if _, err := r.orch.DB().Exec(q, args...); err != nil {
		r.t.Fatal(err)
	}
}

// run evaluates once a minute for the given minutes and returns the messages sent meanwhile.
func (r *alertRig) run(minutes int) []string {
	r.t.Helper()
	r.titles = nil
	for range minutes {
		if err := evaluateAlerts(context.Background(), r.orch, r.now); err != nil {
			r.t.Fatal(err)
		}
		r.now = r.now.Add(time.Minute)
	}
	return r.titles
}

func (r *alertRig) expect(got []string, want ...string) {
	r.t.Helper()
	if len(got) != len(want) {
		r.t.Fatalf("messages = %q, want %q", got, want)
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) {
			r.t.Fatalf("message = %q, want %q", got[i], want[i])
		}
	}
}

func (r *alertRig) disk(used int) { r.exec(`UPDATE nodes SET disk_used_gb = ?`, used) }

func TestDiskAlertLifecycle(t *testing.T) {
	rig := newAlertRig(t)
	rig.expect(rig.run(10))

	rig.disk(91)
	rig.expect(rig.run(1))
	rig.disk(50)
	rig.expect(rig.run(1))
	rig.disk(91)
	rig.expect(rig.run(5)) // the spike before does not count
	got := rig.run(1)
	rig.expect(got, "Disk on node alpha is at 91%")
	if !strings.Contains(got[0], "threshold of 85%") {
		t.Fatalf("message lacks the threshold: %q", got[0])
	}
	rig.expect(rig.run(120)) // still full: no repeats

	rig.disk(84)
	rig.expect(rig.run(2))
	rig.expect(rig.run(1), "Disk on node alpha is back to 84%")
}

func TestAlertCooldownSilencesFlapping(t *testing.T) {
	rig := newAlertRig(t)
	rig.disk(91)
	rig.expect(rig.run(6), "is at 91%")
	rig.disk(50)
	rig.expect(rig.run(3), "back to 50%")
	for range 3 {
		rig.disk(91)
		rig.expect(rig.run(7))
		rig.disk(50)
		rig.expect(rig.run(4)) // its start was not sent, so neither is its end
	}
	rig.disk(92)
	rig.expect(rig.run(60), "is at 92%") // still full once the hour is over
}

func TestOfflineNodeFiresOnceForTheNode(t *testing.T) {
	rig := newAlertRig(t)
	rig.disk(95)
	rig.expect(rig.run(6), "Disk on node alpha")
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'unhealthy')`)
	rig.exec(`UPDATE nodes SET status = 'offline'`)
	got := rig.run(30)
	rig.expect(got, "Node alpha is offline") // no service alert, and no disk recovery
	if !strings.Contains(got[0], "Services on it: 1") {
		t.Fatalf("message = %q", got[0])
	}
}

func TestFiringAlertsLeadToTheirPlace(t *testing.T) {
	rig := newAlertRig(t)
	firing := func() string {
		t.Helper()
		var res struct{ Firing []FiringAlert }
		if err := json.Unmarshal(rig.request("GET", "/alerts", "").Body.Bytes(), &res); err != nil || res.Firing == nil {
			t.Fatalf("%+v %v", res, err)
		}
		var out []string
		for _, a := range res.Firing {
			if (a.Since == "") != (a.Rule == ruleCertificate) {
				t.Errorf("since = %+v", a)
			}
			if a.Database != (a.Rule == ruleBackupFailed) {
				t.Errorf("database = %+v", a)
			}
			out = append(out, strings.Join([]string{a.Rule, a.Name, a.NodeID, a.ServiceID, a.ProjectID}, "|"))
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	if got := firing(); got != "" {
		t.Errorf("nothing is wrong, got %s", got)
	}
	rig.disk(91)
	rig.run(6)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'shop', 'shop', 'maintenance')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, ssl, port, path) VALUES ('d', 's', 'shop.test', 1, 80, '/')`)
	rig.exec(`INSERT INTO domain_certificates (domain, service_id, not_before, not_after, checked_at) VALUES ('shop.test', 's', ?, ?, 'x')`,
		time.Now().AddDate(0, 0, -85).UTC().Format(time.RFC3339), time.Now().AddDate(0, 0, 5).UTC().Format(time.RFC3339))
	for rule, target := range map[string]string{ruleDomainDNS: "s shop.test", ruleBackupFailed: "database:s", ruleBackupOverdue: "snapshot"} {
		rig.exec(`INSERT INTO alert_states (rule, target, target_name, firing, since) VALUES (?, ?, 'x', 1, ?)`, rule, target, time.Now().UTC().Format(time.RFC3339))
	}
	if got, want := firing(), "backup_failed|x||s|p backup_overdue|x||| certificate|shop.test||s|p domain_dns|x||s|p node_disk|alpha|n1||"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestConsolesHearOfAChangeInAlerts(t *testing.T) {
	rig := newAlertRig(t)
	sub := rig.orch.Bus().Subscribe()
	defer rig.orch.Bus().Unsubscribe(sub)
	var known []FiringAlert
	heard := func() (n int) {
		known = announceAlerts(t.Context(), rig.orch, known)
		for {
			select {
			case ev := <-sub:
				if ev.Type == events.EventAlertsChanged {
					n++
				}
			default:
				return n
			}
		}
	}
	if n := heard(); n != 0 {
		t.Errorf("nothing fires, heard %d", n)
	}
	rig.disk(91)
	rig.run(6)
	if first, second := heard(), heard(); first != 1 || second != 0 {
		t.Errorf("fires: heard %d, then %d", first, second)
	}
	rig.disk(50)
	rig.run(6)
	if n := heard(); n != 1 {
		t.Errorf("over: heard %d", n)
	}
}

func TestLostProtectionIsReported(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p1', 'p', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, status, maintenance_mode) VALUES ('s1', 'p1', 'n1', 'shop', 'shop', 'docker-image', 'healthy', 1)`)
	rig.exec(`INSERT INTO node_fugu (node_id, status) VALUES ('n1', 'fugu is not running')`)
	rig.expect(rig.run(20)) // nothing goes through it
	rig.exec(`INSERT INTO service_fugu (service_id, settings) VALUES ('s1', '{"mode":"block"}')`)
	got := rig.run(20)
	rig.expect(got, "Fugu does not work on node alpha")
	if !strings.Contains(got[0], "fugu is not running. Services without protection: shop.") {
		t.Errorf("the message says %q", got[0])
	}
	rig.exec(`UPDATE node_fugu SET status = 'running'`)
	rig.expect(rig.run(5), "Fugu works again on node alpha")
	rig.exec(`UPDATE node_fugu SET engine_down = 'standard'`)
	rig.now = rig.now.Add(2 * time.Hour)
	rig.expect(rig.run(20), "Fugu does not work on node alpha")
}

func TestServiceDownAlert(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	for i, status := range []string{"healthy", "stopped", "deploying", "error"} {
		rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES (?, 'p', 'n1', ?, ?, ?)`,
			fmt.Sprintf("s%d", i), status, "svc-"+status, status)
	}
	rig.expect(rig.run(8), "Service healthy is down: it has no running container")

	report := func(state, health string) {
		_, err := rig.orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{
			NodeId: "n1", DiskUsedGb: 50, MemoryUsedMb: 500,
			Containers: []*takov1.ContainerTelemetry{{Name: "tako-app-svc-healthy", ServiceSlug: "svc-healthy", State: state, Health: health}},
		})
		if err != nil {
			t.Fatal(err)
		}
		rig.now = time.Now().UTC()
	}
	report("running", "healthy")
	rig.titles = nil
	for range 3 {
		if err := evaluateAlerts(context.Background(), rig.orch, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	rig.expect(rig.titles, "Service healthy is running again")
}

// #283: a failed redeploy of a dead service is not a recovery.
func TestServiceDownAlertSurvivesAFailedDeploy(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'healthy')`)
	rig.exec(`INSERT INTO deployments (id, service_id, status) VALUES ('d', 's', 'live')`)
	rig.expect(rig.run(8), "Service web is down")
	for _, status := range []string{"deploying", "error"} {
		rig.exec(`UPDATE services SET status = ?`, status)
		rig.expect(rig.run(30))
		if firing := rig.rule(ruleServiceDown).Firing; !slices.Equal(firing, []string{"web"}) {
			t.Fatalf("firing while %s = %v", status, firing)
		}
	}
	rig.heartbeat("web", "running", "healthy")
	rig.expect(rig.run(3), "Service web is running again")
}

// #283: the container can also die while the status already says error.
func TestServiceInErrorCanAlert(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	for _, slug := range []string{"web", "web-api"} {
		rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES (?, 'p', 'n1', ?, ?, 'error')`, slug, slug, slug)
		rig.exec(`INSERT INTO deployments (id, service_id, status) VALUES (?, ?, 'live')`, "dep-"+slug, slug)
	}
	rig.heartbeat("web", "running", "healthy") // its deploy failed, but the previous container still serves
	rig.expect(rig.run(8), "Service web-api is down: it has no running container")

	rig.exec(`UPDATE services SET status = 'stopped'`)
	rig.expect(rig.run(3))
	if firing := rig.rule(ruleServiceDown).Firing; len(firing) != 0 {
		t.Fatalf("a service stopped on purpose still fires: %v", firing)
	}
}

func (r *alertRig) heartbeat(slug, state, health string) {
	r.t.Helper()
	_, err := r.orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{
		NodeId: "n1", DiskUsedGb: 50, MemoryUsedMb: 500,
		Containers: []*takov1.ContainerTelemetry{{Name: "tako-app-" + slug, ServiceSlug: slug, State: state, Health: health}},
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

// cronRig has one active job that was made an hour ago. ran stores a run that ends now.
func cronRig(t *testing.T) (rig *alertRig, ran func(status string, exit int)) {
	rig = newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'not_deployed')`)
	rig.exec(`INSERT INTO cron_jobs (id, service_id, name, schedule, command, updated_at) VALUES ('c', 's', 'nightly', '*/5 * * * *', 'x', ?)`, rig.now.Add(-time.Hour).Format(time.DateTime))
	n := 0
	return rig, func(status string, exit int) {
		n++
		rig.exec(`INSERT INTO cron_job_runs (id, cron_job_id, status, exit_code, output, started_at) VALUES (?, 'c', ?, ?, 'password=hunter2', ?)`, n, status, exit, rig.now.Format(time.DateTime))
	}
}

func TestCronAlertOnceWhenItFailsAndOnceWhenItWorks(t *testing.T) {
	rig, ran := cronRig(t)
	ran("success", 0)
	rig.expect(rig.run(5))
	ran("failed", 3)
	got := rig.run(5)
	rig.expect(got, "Cron job nightly of service web failed")
	if !strings.Contains(got[0], "Exit code: 3") || strings.Contains(got[0], "hunter2") {
		t.Errorf("the message says %q", got[0])
	}
	for range 20 {
		ran("failed", 3)
		rig.expect(rig.run(5))
	}
	if firing := rig.rule(ruleCronFailed).Firing; !slices.Equal(firing, []string{"nightly (web)"}) {
		t.Errorf("firing = %v", firing)
	}
	var res struct{ Firing []FiringAlert }
	if err := json.Unmarshal(rig.request("GET", "/alerts", "").Body.Bytes(), &res); err != nil || len(res.Firing) != 1 || res.Firing[0].ServiceID != "s" || res.Firing[0].ProjectID != "p" {
		t.Errorf("the bell does not lead to the service: %+v %v", res, err)
	}
	ran("success", 0)
	rig.expect(rig.run(5), "Cron job nightly of service web works again")
}

func TestPausedOrDeletedCronLeavesNoAlert(t *testing.T) {
	for name, end := range map[string]func(*alertRig) int{
		"paused": func(rig *alertRig) int {
			return rig.request("PATCH", "/services/s/crons/c", `{"status":"paused"}`).Code
		},
		"deleted": func(rig *alertRig) int { return rig.request("DELETE", "/services/s/crons/c", "").Code },
	} {
		t.Run(name, func(t *testing.T) {
			rig, ran := cronRig(t)
			rig.now = rig.now.Add(-time.Minute) // the API stamps the change with the real time
			ran("failed", 1)
			rig.expect(rig.run(1), "failed")
			if code := end(rig); code != http.StatusOK {
				t.Fatalf("status = %d", code)
			}
			rig.expect(rig.run(3))
			if firing := rig.rule(ruleCronFailed).Firing; len(firing) != 0 {
				t.Fatalf("firing = %v", firing)
			}
			if name == "paused" {
				rig.request("PATCH", "/services/s/crons/c", `{"status":"active"}`)
				rig.expect(rig.run(90)) // it did not run since
			}
		})
	}
}

// Changing the command is how a job gets fixed, so it must not swallow the message that it works again.
func TestEditedCronStillTellsThatItWorks(t *testing.T) {
	rig, ran := cronRig(t)
	rig.now = rig.now.Add(-time.Minute)
	ran("failed", 1)
	rig.expect(rig.run(1), "failed")
	if rec := rig.request("PATCH", "/services/s/crons/c", `{"command":"y"}`); rec.Code != http.StatusOK {
		t.Fatalf("edit = %d %s", rec.Code, rec.Body)
	}
	rig.expect(rig.run(5))
	if len(rig.rule(ruleCronFailed).Firing) != 1 {
		t.Error("the alert ended before the job ran again")
	}
	ran("success", 0)
	rig.expect(rig.run(1), "works again")
}

func TestCronOfAStoppedServiceIsSilent(t *testing.T) {
	rig, ran := cronRig(t)
	rig.exec(`UPDATE services SET status = 'stopped'`)
	rig.exec(`INSERT INTO service_health (service_id, state, at) VALUES ('s', 'stopped', ?)`, rig.now.UnixMilli())
	rig.now = rig.now.Add(time.Minute)
	ran("failed", 1)
	rig.expect(rig.run(5))
	rig.exec(`UPDATE services SET status = 'not_deployed'`)
	rig.exec(`INSERT INTO service_health (service_id, state, at) VALUES ('s', 'running', ?)`, rig.now.UnixMilli())
	rig.expect(rig.run(5)) // that run was while it was stopped
	ran("failed", 1)
	rig.expect(rig.run(1), "Cron job nightly of service web failed")
}

func TestOutOfMemoryAlertAtMostOnceAnHour(t *testing.T) {
	rig, _ := cronRig(t)
	kill := func() {
		rig.exec(`INSERT INTO service_oom_events (id, service_id, node_id, container_name, occurred_at) VALUES (?, 's', 'n1', 'tako-app-web', ?)`, rig.now.String(), rig.now)
	}
	rig.expect(rig.run(5))
	kill()
	rig.expect(rig.run(10), "Service web ran out of memory")
	for range 4 {
		kill()
		rig.expect(rig.run(10))
	}
	if len(rig.rule(ruleServiceOOM).Firing) != 1 {
		t.Error("the alert does not fire")
	}
	rig.expect(rig.run(60)) // over, without a message
	if firing := rig.rule(ruleServiceOOM).Firing; len(firing) != 0 {
		t.Errorf("firing = %v an hour after the last kill", firing)
	}
	kill()
	got := rig.run(1)
	rig.expect(got, "Service web ran out of memory")
	if !strings.Contains(got[0], "on node alpha. Times in the last 24 hours: 6.") {
		t.Errorf("the message says %q", got[0])
	}
}

func TestCronAndMemoryRulesCanBeTurnedOff(t *testing.T) {
	rig, ran := cronRig(t)
	if rec := rig.request("PUT", "/alerts/rules", `{"rules":[{"id":"cron_failed","enabled":false},{"id":"service_oom","enabled":false}]}`); rec.Code != http.StatusOK {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body)
	}
	ran("failed", 1)
	rig.exec(`INSERT INTO service_oom_events (id, service_id, node_id, container_name, occurred_at) VALUES ('o', 's', 'n1', 'tako-app-web', ?)`, rig.now)
	rig.expect(rig.run(5))
}

func TestBackupAlerts(t *testing.T) {
	rig := newAlertRig(t)
	rig.set("backup_schedule", map[string]any{"enabled": true, "frequency": "daily"})
	rig.expect(rig.run(5)) // just scheduled: nothing is late yet
	rig.add(5, nil)
	rig.expect(rig.run(1), "The cluster snapshot is overdue")
	recordSnapshotFailure(context.Background(), rig.orch, fmt.Errorf("disk full"))
	rig.expect(rig.run(5), "The cluster snapshot failed") // and it is still overdue
	rig.add(0, func(s *ClusterBackupSnapshot) { s.CreatedAt = time.Now().UTC().Add(time.Second).Format(time.RFC3339) })
	rig.expect(rig.run(1), "The cluster snapshot works again", "The cluster snapshot is up to date again")
}

// #296: turning a schedule off ends its alerts, but nothing was backed up.
func TestTurningABackupScheduleOffIsNoRecovery(t *testing.T) {
	rig := newAlertRig(t)
	// The test moves the clock by more than two hours, which must not pass the 03:00 of the plans below.
	rig.now = rig.now.Truncate(24 * time.Hour).Add(12 * time.Hour)
	silent := func(rules ...string) {
		t.Helper()
		rig.expect(rig.run(3))
		for _, id := range rules {
			if rule := rig.rule(id); len(rule.Firing) != 0 {
				t.Fatalf("%s still fires: %+v", id, rule)
			}
		}
	}
	rig.set("backup_schedule", map[string]any{"enabled": true, "frequency": "daily"})
	rig.add(5, nil)
	recordSnapshotFailure(context.Background(), rig.orch, fmt.Errorf("disk full"))
	rig.expect(rig.run(1), "The cluster snapshot failed", "The cluster snapshot is overdue")
	rig.set("backup_schedule", map[string]any{"enabled": false, "frequency": "daily"})
	silent(ruleBackupFailed, ruleBackupOverdue)

	// One volume of this service is late, the other one is fine.
	at := func(age time.Duration) string { return rig.now.Add(-age).Format(time.RFC3339) }
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'stopped')`)
	for _, volume := range []string{"late", "fine"} {
		rig.exec(`INSERT INTO service_volume_backup_configs (id, service_id, volume_source, volume_target, enabled, cron_schedule, last_backup_status) VALUES (?1, 's', ?1, '/d', 1, '0 3 * * *', 'completed')`, volume)
	}
	backup := func(volume, status, at string) {
		rig.exec(`INSERT INTO service_volume_backups (id, service_id, volume_source, volume_target, filename, status, storage_source, completed_at) VALUES (?1 || ?2 || ?3, 's', ?1, '/d', 'f', ?2, 'local', ?3)`, volume, status, at)
		rig.exec(`UPDATE service_volume_backup_configs SET last_backup_status = ?2 WHERE id = ?1`, volume, status)
	}
	disable := func(volume string) {
		rig.exec(`UPDATE service_volume_backup_configs SET enabled = 0, updated_at = ?2 WHERE id = ?1`, volume, rig.now.Format(time.DateTime))
	}
	backup("late", "completed", at(100*time.Hour))
	backup("fine", "completed", at(0))
	rig.expect(rig.run(1), "service web is overdue")
	disable("late")
	silent(ruleBackupOverdue)

	// The plan that is left still tells when it fails and when it works again.
	backup("fine", "failed", at(0))
	rig.expect(rig.run(1), "service web failed")
	backup("fine", "completed", at(0))
	rig.expect(rig.run(1), "service web works again")
	rig.now = rig.now.Add(2 * alertCooldown)
	backup("fine", "failed", at(0))
	rig.expect(rig.run(1), "service web failed")
	disable("fine")
	silent(ruleBackupFailed)
}

// #371: deleting the plan leaves nothing behind that says its backup was late.
func TestDeletingALateBackupPlanIsNoRecovery(t *testing.T) {
	rig := newAlertRig(t)
	at := func(age time.Duration) string { return rig.now.Add(-age).Format(time.RFC3339) }
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'stopped')`)
	for volume, age := range map[string]time.Duration{"late": 100 * time.Hour, "later": 101 * time.Hour, "fine": 0} {
		rig.exec(`INSERT INTO service_volume_backup_configs (id, service_id, volume_source, volume_target, enabled, cron_schedule, last_backup_status) VALUES (?1, 's', ?1, '/d', 1, '0 3 * * *', 'completed')`, volume)
		rig.exec(`INSERT INTO service_volume_backups (id, service_id, volume_source, volume_target, filename, status, storage_source, completed_at) VALUES (?1, 's', ?1, '/d', 'f', 'completed', 'local', ?2)`, volume, at(age))
	}
	remove := func(volume string) {
		t.Helper()
		if rec := rig.request(http.MethodDelete, "/services/s/volume-backups/configs/"+volume, ""); rec.Code != http.StatusOK {
			t.Fatalf("delete = %d %s", rec.Code, rec.Body)
		}
	}
	rig.expect(rig.run(1), "service web is overdue")
	remove("late")
	rig.expect(rig.run(2))
	if len(rig.rule(ruleBackupOverdue).Firing) != 1 {
		t.Error("the alert ended while another backup of the service is still late")
	}
	remove("later")
	rig.expect(rig.run(2))
	if len(rig.rule(ruleBackupOverdue).Firing) != 0 {
		t.Error("the alert of a deleted plan still fires")
	}
}

func TestDisabledRuleAndDeletedTargetStaySilent(t *testing.T) {
	rig := newAlertRig(t)
	rig.disk(95)
	rig.expect(rig.run(6), "Disk on node")
	if rec := rig.request("PUT", "/alerts/rules", `{"rules":[{"id":"node_disk","enabled":false,"threshold":85,"minutes":5}]}`); rec.Code != 200 {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body)
	}
	rig.expect(rig.run(10))
	if rule := rig.rule(ruleDisk); rule.Enabled || len(rule.Firing) != 0 || rule.LastTarget != "alpha" || rule.LastFiredAt == "" {
		t.Fatalf("rule = %+v", rule)
	}
	rig.exec(`UPDATE nodes SET status = 'offline'`)
	rig.expect(rig.run(6), "is offline")
	rig.exec(`DELETE FROM nodes`)
	rig.expect(rig.run(3))
	if rule := rig.rule(ruleNodeOffline); len(rule.Firing) != 0 {
		t.Fatalf("a deleted node still fires: %+v", rule)
	}
}

func TestFailedDeliveryIsVisibleAndRetried(t *testing.T) {
	rig := newAlertRig(t)
	rig.refuse = true
	rig.disk(95)
	rig.run(6)
	body := rig.request("GET", "/alerts", "").Body.String()
	if !strings.Contains(body, `"channel":"Discord"`) || !strings.Contains(body, "HTTP 404") {
		t.Fatalf("the failure is not visible: %s", body)
	}
	rig.refuse = false
	rig.expect(rig.run(3), "Disk on node alpha")
	if body := rig.request("GET", "/alerts", "").Body.String(); !strings.Contains(body, `"deliveryFailures":[]`) {
		t.Fatalf("the failure outlives a working delivery: %s", body)
	}
}

// #281: a recovery that no channel took is sent again.
func TestRecoveryIsRetried(t *testing.T) {
	rig := newAlertRig(t)
	rig.disk(91)
	rig.expect(rig.run(6), "is at 91%")
	rig.refuse = true
	rig.disk(50)
	rig.expect(rig.run(4))
	if firing := rig.rule(ruleDisk).Firing; len(firing) != 0 {
		t.Fatalf("firing = %v after the recovery", firing)
	}
	rig.refuse = false
	rig.expect(rig.run(5), "is back to 50%")
	rig.expect(rig.run(60))
}

// #281: the channel that took the recovery does not hear it again while the other one is retried.
func TestEachChannelHearsTheStartAndTheEndOnce(t *testing.T) {
	rig := newAlertRig(t)
	var slack []string
	refuse := true
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var msg struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&msg)
		slack = append(slack, msg.Text)
	}))
	defer hook.Close()
	rig.set("platform_settings", map[string]any{"notificationsEnabled": true, "webhookUrl": rig.hookURL, "slackWebhookUrl": hook.URL})

	rig.disk(91)
	rig.expect(rig.run(20), "is at 91%")
	refuse = false
	rig.expect(rig.run(30))
	rig.expect(slack, "is at 91%")
	refuse = true
	rig.disk(50)
	rig.expect(rig.run(20), "is back to 50%")
	refuse = false
	rig.expect(rig.run(30))
	rig.expect(slack, "is at 91%", "is back to 50%")

	// It never heard of this one, so it does not hear its end either.
	rig.run(60)
	slack, refuse = nil, true
	rig.disk(92)
	rig.expect(rig.run(10), "is at 92%")
	rig.disk(50)
	rig.expect(rig.run(3), "is back to 50%")
	refuse = false
	rig.expect(rig.run(60))
	rig.expect(slack)
}

// #282: an alert from before the first channel existed is sent once there is one.
func TestAlertWaitsForAChannel(t *testing.T) {
	rig := newAlertRig(t)
	rig.set("platform_settings", map[string]any{"notificationsEnabled": true})
	rig.disk(91)
	rig.expect(rig.run(10))
	rig.set("platform_settings", map[string]any{"notificationsEnabled": true, "webhookUrl": rig.hookURL})
	rig.expect(rig.run(10), "is at 91%")

	rig.set("platform_settings", map[string]any{"notificationsEnabled": true})
	rig.exec(`DELETE FROM alert_states`)
	rig.run(10)
	rig.disk(50)
	rig.run(5)
	rig.set("platform_settings", map[string]any{"notificationsEnabled": true, "webhookUrl": rig.hookURL})
	rig.expect(rig.run(10)) // over before anybody could hear of it
}

func TestAlertRulesAreValidated(t *testing.T) {
	rig := newAlertRig(t)
	for _, body := range []string{
		`{"rules":[{"id":"nope","enabled":true}]}`,
		`{"rules":[{"id":"node_disk","enabled":true,"threshold":0,"minutes":5}]}`,
		`{"rules":[{"id":"node_disk","enabled":true,"threshold":101,"minutes":5}]}`,
		`{"rules":[{"id":"node_offline","enabled":true,"minutes":0}]}`,
	} {
		if rec := rig.request("PUT", "/alerts/rules", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, rec.Code)
		}
	}
	if rec := rig.request("PUT", "/alerts/rules", `{"rules":[{"id":"node_disk","enabled":true,"threshold":70,"minutes":2}]}`); rec.Code != 200 {
		t.Fatalf("valid rule = %d %s", rec.Code, rec.Body)
	}
	rig.disk(75)
	rig.expect(rig.run(3), "is at 75%")
	if !rig.rule(ruleMemory).Enabled {
		t.Error("saving one rule changed another")
	}
}

func (r *alertRig) request(method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r.router.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body)))
	return rec
}

func (r *alertRig) rule(id string) AlertRuleStatus {
	r.t.Helper()
	var res struct{ Rules []AlertRuleStatus }
	if err := json.Unmarshal(r.request("GET", "/alerts", "").Body.Bytes(), &res); err != nil {
		r.t.Fatal(err)
	}
	i := slices.IndexFunc(res.Rules, func(s AlertRuleStatus) bool { return s.ID == id })
	return res.Rules[i]
}
