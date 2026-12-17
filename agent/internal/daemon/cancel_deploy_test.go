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
