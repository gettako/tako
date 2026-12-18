package daemon

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestDaemonCancelActiveDeploy(t *testing.T) {
	d := &Daemon{}

	depCtx, cancel := context.WithCancel(context.Background())
	d.registerActiveDeploy("dep-running-1", cancel)

	var wg sync.WaitGroup
	wg.Add(1)
	canceledObserved := false
	go func() {
		defer wg.Done()
		<-depCtx.Done()
		canceledObserved = true
	}()

	if !d.cancelActiveDeploy("dep-running-1") {
		t.Fatalf("expected cancelActiveDeploy to find and cancel active deploy")
	}
	wg.Wait()
	if !canceledObserved {
		t.Fatalf("expected active deploy context to be cancelled")
	}

	d.unregisterActiveDeploy("dep-running-1")
	if d.cancelActiveDeploy("dep-running-1") {
		t.Fatalf("expected cancelActiveDeploy to return false after unregister")
	}

	// Ensure context cancellation propagates cleanly within bounded time
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	d.registerActiveDeploy("dep-running-2", cancel2)
	d.cancelActiveDeploy("dep-running-2")
	select {
	case <-ctx2.Done():
	case <-time.After(200 * time.Millisecond):
		t.Fatalf("expected ctx2 to cancel immediately")
	}
}

func TestActiveDeploymentIDs(t *testing.T) {
	d := &Daemon{}
	if got := d.activeDeploymentIDs(); len(got) != 0 {
		t.Fatalf("expected none, got %v", got)
	}
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.registerActiveDeploy("dep-b", cancel)
	d.registerActiveDeploy("dep-a", cancel)
	if got := d.activeDeploymentIDs(); len(got) != 2 || got[0] != "dep-a" || got[1] != "dep-b" {
		t.Fatalf("got %v", got)
	}
	d.unregisterActiveDeploy("dep-a")
	if got := d.activeDeploymentIDs(); len(got) != 1 || got[0] != "dep-b" {
		t.Fatalf("got %v", got)
	}
}

func TestWaitForDeploysReturnsWhenDrained(t *testing.T) {
	d := &Daemon{}
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.registerActiveDeploy("dep-1", cancel)
	go func() {
		time.Sleep(300 * time.Millisecond)
		d.unregisterActiveDeploy("dep-1")
	}()
	start := time.Now()
	d.waitForDeploys(5 * time.Second)
	if elapsed := time.Since(start); elapsed < 250*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("expected to wait for the deploy to finish, waited %v", elapsed)
	}
}

func TestWaitForDeploysGivesUpAfterGrace(t *testing.T) {
	d := &Daemon{}
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.registerActiveDeploy("dep-stuck", cancel)
	start := time.Now()
	d.waitForDeploys(400 * time.Millisecond)
	if elapsed := time.Since(start); elapsed < 350*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("expected to stop waiting after the grace period, waited %v", elapsed)
	}
}

func TestShutdownGraceFromEnv(t *testing.T) {
	t.Setenv("TAKO_SHUTDOWN_GRACE", "90s")
	if got := shutdownGrace(); got != 90*time.Second {
		t.Fatalf("got %v", got)
	}
	t.Setenv("TAKO_SHUTDOWN_GRACE", "garbage")
	if got := shutdownGrace(); got != defaultShutdownGrace {
		t.Fatalf("got %v", got)
	}
}
