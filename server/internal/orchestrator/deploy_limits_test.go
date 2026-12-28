package orchestrator

import (
	"context"
	"sync"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestDeployLimits(t *testing.T) {
	rig := newMoveRig(t)
	ctx := context.Background()
	if l, err := rig.orch.DeployLimits(ctx, "a"); err != nil || l != (DeployLimits{1024, 100}) {
		t.Fatalf("a node starts with %+v, %v", l, err)
	}
	for _, bad := range []DeployLimits{{-1, 0}, {0, 1<<20 + 1}} {
		if bad.Check() == nil {
			t.Errorf("%+v is fine", bad)
		}
	}
	if err := rig.orch.SetDeployLimits(ctx, "a", DeployLimits{2048, 0}); err != nil {
		t.Fatal(err)
	}
	for trigger, want := range map[string]string{"": "2048 0", "manual": "2048 0", "move": "2048 0", "auto_rollback": " ", "manual_rollback": " ", "scale": " ", "autoscale": " "} {
		env := map[string]string{}
		if err := rig.orch.limitDeploy(ctx, "a", trigger, env); err != nil {
			t.Fatal(err)
		}
		if got := env["_TAKO_MIN_FREE_DISK_MB"] + " " + env["_TAKO_MIN_FREE_MEMORY_MB"]; got != want {
			t.Errorf("%q asks for %q, want %q", trigger, got, want)
		}
	}
	if err := rig.orch.limitDeploy(ctx, "gone", "", map[string]string{}); err == nil {
		t.Error("a node that is not there has limits")
	}
}

// A refused deploy changes nothing, so the version that runs is left alone.
func TestARefusedDeployStartsNoRollback(t *testing.T) {
	rig := newMoveRig(t)
	var mu sync.Mutex
	deploys := 0
	rig.deploy = func(string) []*takov1.DeployLogChunk {
		mu.Lock()
		defer mu.Unlock()
		deploys++
		return []*takov1.DeployLogChunk{{Step: resourcesStep, Message: "Not started: this node has 5 MB of disk free", IsError: true, PreviousUntouched: true}}
	}
	dep, err := rig.orch.TriggerDeploy(context.Background(), "s")
	if err != nil {
		t.Fatal(err)
	}
	rig.waitDeployment(dep.ID, "failed")
	time.Sleep(200 * time.Millisecond) // a rollback would follow
	mu.Lock()
	defer mu.Unlock()
	if n := rig.str("SELECT COUNT(*) FROM deployments WHERE trigger = 'auto_rollback'"); deploys != 1 || n != "0" {
		t.Errorf("%d deploys, %s rollbacks", deploys, n)
	}
	if got := rig.str("SELECT status FROM services WHERE id = 's'"); got != "healthy" {
		t.Errorf("service is %s", got)
	}
}
