package orchestrator

import (
	"context"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #428: open consoles polled because these changes were never announced.
func TestDeploymentAndHealthChangesAreAnnounced(t *testing.T) {
	rig := newHealthRig(t)
	rig.deploy = func(string) []*takov1.DeployLogChunk {
		return []*takov1.DeployLogChunk{{Step: "Build", Message: "building"}}
	}
	sub := rig.orch.bus.Subscribe()
	defer rig.orch.bus.Unsubscribe(sub)
	announced := func(what string, ok func() bool) {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for {
			select {
			case ev := <-sub:
				if ev.Type == events.EventServiceUpdated && ok() {
					return
				}
			case <-timeout:
				t.Fatalf("%s was not announced", what)
			}
		}
	}

	dep, err := rig.orch.TriggerDeploy(context.Background(), "s")
	if err != nil {
		t.Fatal(err)
	}
	status := func(want string) func() bool {
		return func() bool { return rig.str(`SELECT status FROM deployments WHERE id = ?`, dep.ID) == want }
	}
	announced("the start of the build", status("building"))
	if _, err := rig.orch.CancelDeployment(context.Background(), dep.ID); err != nil {
		t.Fatal(err)
	}
	announced("the end of the deployment", status("cancelled"))

	rig.check(&takov1.ContainerTelemetry{Name: "tako-app-web", Health: "unhealthy"})
	announced("the failing health check", func() bool {
		health, _ := rig.orch.CurrentHealth("s")
		return health.State == HealthUnhealthy
	})
}
