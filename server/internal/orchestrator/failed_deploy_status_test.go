package orchestrator

import (
	"context"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #498: a deployment that failed before it touched a container took a healthy service to error, and
// its log blamed a health check that never ran.
func TestAFailedDeployOnlyTakesDownWhatItTouched(t *testing.T) {
	untouched := &takov1.DeployLogChunk{Step: "Deploy", Message: "env file missing", IsError: true, PreviousUntouched: true}
	for name, c := range map[string]struct {
		setup   string
		answer  *takov1.DeployLogChunk // nil: the agent never answers
		offline bool
		want    string
		log     string
	}{
		"nothing touched":                     {answer: untouched, want: "healthy", log: "The deployment failed. Auto-rollback is disabled"},
		"nothing touched, stopped service":    {setup: `UPDATE services SET status = 'stopped'`, answer: untouched, want: "stopped"},
		"nothing touched, broken before":      {setup: `UPDATE services SET status = 'error'`, answer: untouched, want: "error"},
		"nothing touched, never ran":          {setup: `DELETE FROM deployments`, answer: untouched, want: "error"},
		"containers replaced":                 {answer: &takov1.DeployLogChunk{Step: "Deploy", Message: "exit 1", IsError: true}, want: "error", log: "The deployment failed. Auto-rollback is disabled"},
		"containers replaced, health check":   {answer: &takov1.DeployLogChunk{Step: "Health check", Message: "exit 1", IsError: true}, want: "error", log: "Health check failure detected. Auto-rollback is disabled"},
		"the agent never answers":             {want: "error", log: "timeout"},
		"no agent, so nothing reached a node": {offline: true, want: "healthy", log: "No active agent"},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newMoveRig(t)
			rig.exec(`UPDATE services SET auto_rollback_enabled = 0`)
			if c.setup != "" {
				rig.exec(c.setup)
			}
			if c.offline {
				rig.orch.UnregisterAgentSession("a")
			}
			if c.answer != nil {
				rig.deploy = func(string) []*takov1.DeployLogChunk { return []*takov1.DeployLogChunk{c.answer} }
			} else {
				rig.orch.deployTimeout, rig.orch.deployCancelGrace = 50*time.Millisecond, 50*time.Millisecond
			}
			dep, err := rig.orch.TriggerDeploy(context.Background(), "s")
			if err != nil {
				t.Fatal(err)
			}
			rig.waitDeployment(dep.ID, "failed")
			rig.wait("the end of the log", func() bool {
				return strings.Contains(rig.str("SELECT logs FROM deployments WHERE id = ?", dep.ID), c.log)
			})
			time.Sleep(50 * time.Millisecond) // the status of the service follows
			if got := rig.str("SELECT status FROM services WHERE id = 's'"); got != c.want {
				t.Errorf("service is %s, want %s", got, c.want)
			}
			if log := rig.str("SELECT logs FROM deployments WHERE id = ?", dep.ID); c.answer.GetStep() != "Health check" && strings.Contains(log, "ealth check") {
				t.Errorf("the log blames a health check that never ran:\n%s", log)
			}
		})
	}
}

// The rollback of such a deployment can fail for the same reason, as in #498.
func TestAFailedRollbackThatTouchedNothingKeepsTheServiceHealthy(t *testing.T) {
	rig := newMoveRig(t)
	rig.deploy = func(string) []*takov1.DeployLogChunk {
		return []*takov1.DeployLogChunk{{Step: "Deploy", Message: "env file missing", IsError: true, PreviousUntouched: true}}
	}
	dep, err := rig.orch.TriggerDeploy(context.Background(), "s")
	if err != nil {
		t.Fatal(err)
	}
	rig.wait("the failed rollback", func() bool {
		return rig.str("SELECT COUNT(*) FROM deployments WHERE trigger = 'auto_rollback' AND status = 'failed' AND logs LIKE '%Rollback deployment failed%'") == "1"
	})
	if got := rig.str("SELECT status FROM services WHERE id = 's'"); got != "healthy" {
		t.Errorf("service is %s, want healthy", got)
	}
	if log := rig.str("SELECT status || logs FROM deployments WHERE id = ?", dep.ID); !strings.HasPrefix(log, "failed_rolled_back") || strings.Contains(log, "Health check") {
		t.Errorf("deployment = %s", log)
	}
}
