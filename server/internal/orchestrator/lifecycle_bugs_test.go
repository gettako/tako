package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/security"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #250: containers and routes are named after the slug alone.
func TestOneNodeNeverRunsTwoServicesOfOneName(t *testing.T) {
	rig := newMoveRig(t)
	create := func(node, slug string) error {
		_, err := rig.orch.CreateService(context.Background(), CreateServiceParams{ProjectID: "q", NodeID: node, Name: "Web", Slug: slug, Image: "nginx:1"})
		return err
	}
	for _, slug := range []string{"web", "WEB"} {
		if err := create("a", slug); !errors.Is(err, ErrSlugTaken) || !strings.Contains(err.Error(), "node alpha already runs a service named "+slug) {
			t.Errorf("create %s = %v", slug, err)
		}
	}
	// The name is also taken while the service is on its way there.
	dep := rig.move()
	if err := create("b", "web"); !errors.Is(err, ErrSlugTaken) {
		t.Errorf("create during the move = %v", err)
	}
	rig.exec("UPDATE deployments SET status = 'failed' WHERE id = ?", dep)
	if err := create("b", "web"); err != nil {
		t.Errorf("create on a node without that name = %v", err)
	}
	if _, err := rig.try("b"); err == nil || !strings.Contains(err.Error(), "already runs a service named web") {
		t.Errorf("move onto the same name = %v", err)
	}
}

// #254: the node is about to be shut down once it reports that it is empty.
func TestNodeIsNotDrainedBeforeTheOldContainersAreGone(t *testing.T) {
	rig := newMoveRig(t)
	old := leaveRetryInterval
	leaveRetryInterval = 20 * time.Millisecond
	t.Cleanup(func() { leaveRetryInterval = old })
	rig.drain("a", true)
	rig.mu.Lock()
	rig.refuse = "remove"
	rig.deploy = func(string) []*takov1.DeployLogChunk {
		return []*takov1.DeployLogChunk{{Step: "Live", Message: "serving"}}
	}
	rig.mu.Unlock()
	dep := rig.move()
	rig.wait("several removals", func() bool { return strings.Count(rig.tasks(), "a remove") >= 3 })
	if rig.orch.NodeDrained(context.Background(), rig.node("a")) {
		t.Fatal("drained while the old containers still run")
	}
	if taken, err := rig.orch.slugTaken(context.Background(), "a", "web", ""); err != nil || !strings.Contains(taken, "still being removed") {
		t.Errorf("the name on the old node = %q, %v", taken, err)
	}
	rig.mu.Lock()
	rig.refuse = ""
	rig.mu.Unlock()
	rig.wait("an empty node", func() bool { return rig.orch.NodeDrained(context.Background(), rig.node("a")) })
	rig.wait("the note", func() bool {
		return strings.Contains(rig.str("SELECT logs FROM deployments WHERE id = ?", dep), "Removed the old containers and routes from alpha")
	})
}

// #260
func TestRollbackOnlyToWhatWasLive(t *testing.T) {
	rig := newMoveRig(t)
	for _, status := range []string{"failed", "failed_rolled_back", "cancelled", "queued", "building", "skipped"} {
		rig.exec("UPDATE deployments SET status = ? WHERE id = 'old'", status)
		if _, err := rig.orch.RollbackDeployment(context.Background(), "old"); !errors.Is(err, ErrInvalidRollbackTarget) {
			t.Errorf("%s = %v", status, err)
		}
	}
	rig.exec("UPDATE deployments SET status = 'superseded' WHERE id = 'old'")
	if _, err := rig.orch.RollbackDeployment(context.Background(), "old"); err != nil {
		t.Errorf("superseded = %v", err)
	}
}

// #261
func TestRollbackRestoresWhatWasBuiltAndMounted(t *testing.T) {
	rig := newMoveRig(t)
	ctx := context.Background()
	const fields = "SELECT compose_file || '|' || dockerfile || '|' || build_command || '|' || volumes || '|' || port_mappings FROM services WHERE id = 's'"
	set := func(v string) {
		rig.exec("UPDATE services SET compose_file = ?1, dockerfile = ?1, build_command = ?1, volumes = ?1, port_mappings = ?1 WHERE id = 's'", v)
	}
	set("good")
	srv, _ := rig.orch.queries.GetServiceByID(ctx, "s")
	rig.exec("UPDATE deployments SET config_snapshot = ? WHERE id = 'old'", rig.orch.marshalDeploymentConfigSnapshot(ctx, srv))
	set("broken")
	if _, err := rig.orch.RollbackDeployment(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if got := rig.str(fields); got != "good|good|good|good|good" {
		t.Errorf("after the rollback: %s", got)
	}

	// A snapshot from before this was recorded says nothing about these fields.
	rig.exec(`UPDATE deployments SET status = 'superseded', config_snapshot = '{"image":"nginx:1"}' WHERE id = 'old'`)
	set("current")
	if _, err := rig.orch.RollbackDeployment(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if got := rig.str(fields); got != "current|current|current|current|current" {
		t.Errorf("after a rollback to an old snapshot: %s", got)
	}
}

// #664: the version to go back to may be from before a variable became a secret.
func TestRollbackKeepsSecretsSecret(t *testing.T) {
	rig := newMoveRig(t)
	ctx := context.Background()
	rig.exec(`INSERT INTO service_env_vars (id, service_id, key, value) VALUES ('e', 's', 'DATABASE_URL', 'old-url'), ('m', 's', 'MODE', 'old')`)
	srv, _ := rig.orch.queries.GetServiceByID(ctx, "s")
	rig.exec("UPDATE deployments SET config_snapshot = ? WHERE id = 'old'", rig.orch.marshalDeploymentConfigSnapshot(ctx, srv))
	rig.exec(`UPDATE service_env_vars SET value = 'enc', is_secret = 1 WHERE id = 'e'`)
	if _, err := rig.orch.RollbackDeployment(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if got := rig.str("SELECT value || is_secret FROM service_env_vars WHERE key = 'MODE'"); got != "old0" {
		t.Errorf("MODE = %s", got)
	}
	stored := rig.str("SELECT value FROM service_env_vars WHERE key = 'DATABASE_URL' AND is_secret = 1")
	if plain, err := security.Decrypt(stored); err != nil || plain != "old-url" || stored == plain {
		t.Errorf("DATABASE_URL is stored as %q, which reads as %q, %v", stored, plain, err)
	}
}

// #408: what a snapshot does not have comes from the service as it is now, up to the task of the agent.
func TestRollbackToAnOldSnapshotKeepsWhatItDoesNotHave(t *testing.T) {
	const ports, volumes = `[{"hostPort":53,"containerPort":53,"protocol":"udp"}]`, `[{"type":"bind","source":"/opt/dns","target":"/work"}]`
	rig := newMoveRig(t)
	tasks := make(chan *takov1.MasterTask, 1)
	rig.orch.RegisterAgentSession("a", tasks)
	rig.exec(`UPDATE services SET port_mappings = ?, volumes = ?, health_check_path = '/up', health_check_port = 3000,
		health_check_interval = 7, health_check_timeout = 8, health_check_retries = 9, health_check_initial_delay = 60 WHERE id = 's'`, ports, volumes)
	rig.exec(`INSERT INTO service_env_vars (id, service_id, key, value) VALUES ('e', 's', 'MODE', 'dns')`)
	rig.exec(`UPDATE deployments SET config_snapshot = '{"image":"nginx:1"}' WHERE id = 'old'`)
	if _, err := rig.orch.RollbackDeployment(context.Background(), "old"); err != nil {
		t.Fatal(err)
	}
	select {
	case task := <-tasks:
		env := task.GetDeploy().GetEnvVars()
		for key, want := range map[string]string{
			"_TAKO_PORT_MAPPINGS": ports, "_TAKO_VOLUMES": volumes, "MODE": "dns", "TAKO_HEALTHCHECK_PATH": "/up",
			"TAKO_HEALTHCHECK_PORT": "3000", "TAKO_HEALTHCHECK_INTERVAL": "7", "TAKO_HEALTHCHECK_TIMEOUT": "8",
			"TAKO_HEALTHCHECK_RETRIES": "9", "TAKO_HEALTHCHECK_INITIAL_DELAY": "60",
		} {
			if env[key] != want {
				t.Errorf("%s = %q, want %q", key, env[key], want)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no deploy reached the agent")
	}
}

// A port and a delay of 0 are not in the JSON, but a snapshot with an interval has recorded them.
func TestRollbackRestoresAHealthCheckWithoutItsOwnPort(t *testing.T) {
	rig := newMoveRig(t)
	ctx := context.Background()
	rig.exec("UPDATE services SET health_check_port = 0, health_check_initial_delay = 0 WHERE id = 's'")
	srv, _ := rig.orch.queries.GetServiceByID(ctx, "s")
	rig.exec("UPDATE deployments SET config_snapshot = ? WHERE id = 'old'", rig.orch.marshalDeploymentConfigSnapshot(ctx, srv))
	rig.exec("UPDATE services SET health_check_port = 9999, health_check_initial_delay = 60 WHERE id = 's'")
	if _, err := rig.orch.RollbackDeployment(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if got := rig.str("SELECT health_check_port || '|' || health_check_initial_delay FROM services WHERE id = 's'"); got != "0|0" {
		t.Errorf("port|delay = %s, want 0|0", got)
	}
}

// #408: the variables are replaced as a whole or not at all.
func TestRollbackThatCannotRestoreTheEnvLosesNothing(t *testing.T) {
	rig := newMoveRig(t)
	rig.exec(`INSERT INTO service_env_vars (id, service_id, key, value) VALUES ('e', 's', 'TOKEN', 'current')`)
	rig.exec(`UPDATE deployments SET config_snapshot = '{"env":[{"key":"A","value":"1"},{"key":"FAILS","value":"2"}]}' WHERE id = 'old'`)
	rig.exec(`CREATE TRIGGER fails BEFORE INSERT ON service_env_vars WHEN NEW.key = 'FAILS' BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	if _, err := rig.orch.RollbackDeployment(context.Background(), "old"); err == nil {
		t.Error("the rollback went on without its variables")
	}
	if got := rig.str("SELECT group_concat(key || '=' || value) FROM service_env_vars WHERE service_id = 's'"); got != "TOKEN=current" {
		t.Errorf("variables = %s", got)
	}
}

// #253: the agent would otherwise put it live after it was reported as failed.
func TestDeployThatRunsOutOfTimeIsStoppedOnTheAgent(t *testing.T) {
	for name, c := range map[string]struct{ answer, status string }{
		"stops":           {"Deploy", "failed"},
		"says nothing":    {"", "failed"},
		"was just faster": {"Live", "live"},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newMoveRig(t)
			rig.orch.deployTimeout, rig.orch.deployCancelGrace = 50*time.Millisecond, 300*time.Millisecond
			dep, err := rig.orch.TriggerDeploy(context.Background(), "s")
			if err != nil {
				t.Fatal(err)
			}
			rig.wait("the cancel", func() bool { return strings.Contains(rig.tasks(), "a cancel-deploy") })
			if c.answer != "" {
				rig.orch.GetAgentSession("a").HandleResult(&takov1.AgentTaskResult{TaskId: dep.ID, Result: &takov1.AgentTaskResult_DeployLog{
					DeployLog: &takov1.DeployLogChunk{Step: c.answer, Message: "cancelled", IsError: c.answer != "Live"},
				}})
			}
			state := func() string { return rig.str("SELECT status || ' ' || logs FROM deployments WHERE id = ?", dep.ID) }
			rig.wait("the result", func() bool {
				return strings.HasPrefix(state(), c.status+" ") && (c.status == "live" || strings.Contains(state(), "timeout after 15 minutes"))
			})
			if n := rig.str("SELECT COUNT(*) FROM deployments WHERE trigger = 'auto_rollback'"); n != "0" {
				t.Error("rolled back although the old revision never stopped")
			}
		})
	}
}

// #253: a Compose deploy that was cancelled, or ran out of time, during its health check left its new
// containers running.
func TestStoppedComposeDeployIsUndone(t *testing.T) {
	replaced := &takov1.DeployLogChunk{Step: "Error", Message: "cancelled", IsError: true, ContainersReplaced: true}
	for name, c := range map[string]struct {
		answer    *takov1.DeployLogChunk
		first     bool // nothing served before
		next      bool // another deployment waits
		timeout   bool
		want, log string
	}{
		"first deploy":             {answer: replaced, first: true, want: "a deploy , a cancel-deploy, a remove", log: "Volumes are kept"},
		"first deploy, timeout":    {answer: replaced, first: true, timeout: true, want: "a deploy , a cancel-deploy, a remove", log: "Volumes are kept"},
		"with a previous version":  {answer: replaced, want: "a deploy , a cancel-deploy, a deploy c0ffee11", log: "Going back to old"},
		"previous one, timeout":    {answer: replaced, timeout: true, want: "a deploy , a cancel-deploy, a deploy c0ffee11", log: "Going back to old"},
		"an agent that went on":    {answer: &takov1.DeployLogChunk{Step: "Live", Message: "up"}, want: "a deploy , a cancel-deploy, a deploy c0ffee11", log: "Going back to old"},
		"stopped in time":          {answer: &takov1.DeployLogChunk{Step: "Error", Message: "cancelled", IsError: true}, want: "a deploy , a cancel-deploy"},
		"another deployment waits": {answer: replaced, next: true, want: "a deploy , a cancel-deploy, a deploy deadbee2"},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newMoveRig(t)
			ctx := context.Background()
			rig.exec(`UPDATE services SET type = 'compose', image = '', compose_file = 'services: {web: {image: web}}' WHERE id = 's'`)
			if c.first {
				rig.exec(`DELETE FROM deployments`)
			}
			if c.timeout {
				rig.orch.deployTimeout = 100 * time.Millisecond
			}
			first := true
			rig.deploy = func(string) []*takov1.DeployLogChunk {
				if first {
					first = false
					return nil
				}
				return []*takov1.DeployLogChunk{{Step: "Live", Message: "up"}}
			}
			dep, err := rig.orch.TriggerDeploy(ctx, "s")
			if err != nil {
				t.Fatal(err)
			}
			rig.wait("the deploy", func() bool { return strings.HasPrefix(rig.tasks(), "a deploy ") })
			status := "failed"
			if !c.timeout {
				status = "cancelled"
				if c.next {
					if _, err := rig.orch.TriggerDeployWithParams(ctx, "s", "", "deadbee2"); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := rig.orch.CancelDeployment(ctx, dep.ID); err != nil {
					t.Fatal(err)
				}
			}
			rig.wait("the cancel", func() bool { return strings.HasSuffix(rig.tasks(), "a cancel-deploy") })
			rig.orch.GetAgentSession("a").HandleResult(&takov1.AgentTaskResult{TaskId: dep.ID, Result: &takov1.AgentTaskResult_DeployLog{DeployLog: c.answer}})
			rig.wait(c.want, func() bool { return rig.tasks() == c.want })
			rig.wait("the log", func() bool {
				return strings.Contains(rig.str("SELECT logs FROM deployments WHERE id = ?", dep.ID), c.log)
			})
			time.Sleep(50 * time.Millisecond)
			if got := rig.tasks(); got != c.want {
				t.Errorf("tasks = %s, want %s", got, c.want)
			}
			if n := rig.str("SELECT COUNT(*) FROM deployments WHERE trigger = 'auto_rollback'"); c.next && n != "0" {
				t.Error("a rollback was queued behind the newer deployment")
			}
			if got := rig.str("SELECT status FROM deployments WHERE id = ?", dep.ID); got != status {
				t.Errorf("status = %s, want %s", got, status)
			}
		})
	}
}
