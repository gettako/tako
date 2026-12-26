package daemon

import (
	"context"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/deploy"
	"gettako.dev/tako/agent/internal/docker"
)

// #442: a restore wiped the volume while a deploy of the service started its containers.
func TestVolumeRestoreWaitsForTheDeployOfItsService(t *testing.T) {
	d := &Daemon{executor: deploy.NewExecutor(nil)}
	unlock, err := d.executor.LockService(context.Background(), "shop")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := d.restoreVolume(ctx, "tako-app-shop", docker.VolumeRestorePayload{}); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("err = %v", err)
	}
}

// #466: the master refuses this too, but forgets the restore when it restarts.
func TestNothingStartsWhileItsVolumeIsRestored(t *testing.T) {
	d := &Daemon{}
	d.restoring.Store("tako-app-shop", true)
	for _, action := range []string{"start", "restart"} {
		if d.refuseDuringRestore("tako-app-shop", action) == nil {
			t.Errorf("%s was let through", action)
		}
		if err := d.refuseDuringRestore("tako-app-other", action); err != nil {
			t.Errorf("%s of another service: %v", action, err)
		}
	}
	d.restoring.Delete("tako-app-shop")
	if err := d.refuseDuringRestore("tako-app-shop", "start"); err != nil {
		t.Errorf("after the restore: %v", err)
	}
}
