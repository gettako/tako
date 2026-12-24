package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

func imageDeploy(dep, commit string) *takov1.DeployRequest {
	return &takov1.DeployRequest{
		DeploymentId: dep, ServiceId: "srv-1", ServiceName: "web", CommitHash: commit, Image: "web:1",
		Ports: []int32{80}, Domains: []string{commit + "-web.10.0.0.1.sslip.io", "web.example.com"},
	}
}

// Regression test for #253: two deploys of one service ran at once.
func TestDeploysOfOneServiceRunOneAfterTheOther(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	eng := newFakeDockerEngine()
	reached := make(chan struct{})
	hold := make(chan struct{})
	eng.inspectFn = func(id string, call int) (types.ContainerJSON, error) {
		if strings.Contains(id, "aaaaaaaa") && call == 0 {
			close(reached)
			<-hold
		}
		return inspected(0, "always", types.ContainerState{Running: true}, nil), nil
	}
	ex := newTestExecutor(eng)
	names := func() []string {
		eng.mu.Lock()
		defer eng.mu.Unlock()
		return slices.Clone(eng.createdNames)
	}

	firstCtx, cancelFirst := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { first <- ex.ExecuteDeployWithCallback(firstCtx, imageDeploy("dep-a", "aaaaaaaa"), nil) }()
	<-reached

	second := make(chan error, 1)
	go func() {
		second <- ex.ExecuteDeployWithCallback(context.Background(), imageDeploy("dep-b", "bbbbbbbb"), nil)
	}()

	// Another service is not held up.
	other := imageDeploy("dep-c", "cccccccc")
	other.ServiceId, other.ServiceName, other.Domains = "srv-2", "web-api", nil
	if err := ex.ExecuteDeployWithCallback(context.Background(), other, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := names(); slices.Contains(got, "tako-app-web-bbbbbbbb") {
		t.Fatalf("the second deploy started while the first was running: %v", got)
	}

	// The second starts once the first has cleaned up after its cancel.
	cancelFirst()
	close(hold)
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("first: %v", err)
	}
	if err := <-second; err != nil {
		t.Fatalf("second: %v", err)
	}
	if !slices.Contains(eng.removedIDs, "tako-app-web-aaaaaaaa") {
		t.Fatalf("the cancelled deploy left its container behind: %v", eng.removedIDs)
	}
	route, err := os.ReadFile(filepath.Join(os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR"), "web.yml"))
	if err != nil || !strings.Contains(string(route), "tako-app-web-bbbbbbbb") {
		t.Fatalf("route: %v\n%s", err, route)
	}
}

// Regression test for #253: a queued deploy must give up when it is cancelled, not deadlock.
func TestCancelledDeployLeavesTheQueue(t *testing.T) {
	ex := newTestExecutor(newFakeDockerEngine())
	unlock, err := ex.LockService(context.Background(), "tako-app-web")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := ex.ExecuteDeployWithCallback(ctx, imageDeploy("dep-a", "aaaaaaaa"), nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	unlock()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	if err := ex.ExecuteDeployWithCallback(context.Background(), imageDeploy("dep-b", "bbbbbbbb"), nil); err != nil {
		t.Fatalf("the service stayed locked: %v", err)
	}
}

// Regression test for #253: redeploying the live revision replaces its container under the same name,
// so cleaning up after a cancel left the service with nothing.
func TestCancelKeepsTheReplacementOfALiveContainer(t *testing.T) {
	for _, live := range []bool{true, false} {
		dyn := t.TempDir()
		t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dyn)
		eng := newFakeDockerEngine()
		if live {
			eng.containers = []types.Container{{ID: "old", Names: []string{"/tako-app-web-aaaaaaaa"}, State: "running"}}
		}
		ctx, cancel := context.WithCancel(context.Background())
		eng.inspectFn = func(string, int) (types.ContainerJSON, error) {
			cancel()
			return inspected(0, "always", types.ContainerState{Running: true, Health: &types.Health{Status: "starting"}}, nil), nil
		}
		err := newTestExecutor(eng).ExecuteDeployWithCallback(ctx, imageDeploy("dep-a", "aaaaaaaa"), nil)
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("live=%v: err = %v", live, err)
		}
		// One removal makes room for the new container, a second one is the cleanup.
		removals := 0
		for _, id := range eng.removedIDs {
			if id == "tako-app-web-aaaaaaaa" {
				removals++
			}
		}
		if want := map[bool]int{true: 1, false: 2}[live]; removals != want {
			t.Fatalf("live=%v: container removed %d times, want %d", live, removals, want)
		}
		_, statErr := os.Stat(filepath.Join(dyn, "web-aaaaaaaa.yml"))
		if kept := statErr == nil; kept != live {
			t.Fatalf("live=%v: preview route kept = %v", live, kept)
		}
		if _, err := os.Stat(filepath.Join(dyn, "web.yml")); !os.IsNotExist(err) {
			t.Fatalf("live=%v: a cancelled deploy switched the route", live)
		}
	}
}

// cancelOnRemove cancels the deploy at the moment a container is removed.
type cancelOnRemove struct {
	*fakeDockerEngine
	cancel context.CancelFunc
	name   string
}

func (c *cancelOnRemove) ContainerRemove(ctx context.Context, id string, o container.RemoveOptions) error {
	if id == c.name {
		c.cancel()
	}
	return c.fakeDockerEngine.ContainerRemove(ctx, id, o)
}

func (c *cancelOnRemove) ContainerStart(ctx context.Context, id string, o container.StartOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.fakeDockerEngine.ContainerStart(ctx, id, o)
}

// Regression test for #253: a cancel between removing a container and starting its successor left none.
func TestCancelDuringReplacementStillStartsTheNewContainer(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	req := imageDeploy("dep-a", "aaaaaaaa")
	t.Run("same revision", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		eng := &cancelOnRemove{newFakeDockerEngine(), cancel, "tako-app-web-aaaaaaaa"}
		eng.containers = []types.Container{{ID: "old", Names: []string{"/tako-app-web-aaaaaaaa"}}}
		if err := newTestExecutor(eng).ExecuteDeployWithCallback(ctx, req, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		if len(eng.startedIDs) != 1 {
			t.Fatalf("started = %v", eng.startedIDs)
		}
	})
	t.Run("container that gives up its host port", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		eng := &cancelOnRemove{newFakeDockerEngine(), cancel, "live-container-id"}
		eng.containers = []types.Container{{
			ID: "live-container-id", Names: []string{"/tako-app-web-bbbbbbbb"},
			Labels: map[string]string{"tako.service.id": "srv-1"}, Ports: []types.Port{{PublicPort: 80}},
		}}
		r := imageDeploy("dep-a", "aaaaaaaa")
		r.PublishToHost = true
		if err := newTestExecutor(eng).ExecuteDeployWithCallback(ctx, r, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		// Once without the port, then again with it, as the deploy did not happen (#408).
		if len(eng.startedIDs) != 2 || !slices.Equal(eng.createdNames, []string{"tako-app-web-bbbbbbbb", "tako-app-web-bbbbbbbb"}) {
			t.Fatalf("created = %v, started = %v", eng.createdNames, eng.startedIDs)
		}
	})
}

// Regression test for #253: past the route switch a cancel left both revisions behind, half cleaned up.
func TestCancelAfterTheRouteSwitchFinishesTheDeploy(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng := newFakeDockerEngine()
	last := ""
	err := newTestExecutor(eng).ExecuteDeployWithCallback(ctx, imageDeploy("dep-a", "aaaaaaaa"), func(c *takov1.DeployLogChunk) {
		if strings.HasPrefix(c.GetMessage(), "Canonical domain routing updated") {
			cancel()
		}
		last = c.GetStep()
	})
	if err != nil || last != "Live" {
		t.Fatalf("err = %v, last step = %q", err, last)
	}
	if removed := len(eng.removedIDs); removed != 1 {
		t.Fatalf("the serving container was removed: %v", eng.removedIDs)
	}
}

// slowStop takes a while to stop a container and notes how long the caller would still wait.
type slowStop struct {
	*fakeDockerEngine
	deadlines []time.Time
}

func (s *slowStop) ContainerStop(ctx context.Context, id string, o container.StopOptions) error {
	if at, ok := ctx.Deadline(); ok {
		s.deadlines = append(s.deadlines, at)
		time.Sleep(20 * time.Millisecond)
	}
	return s.fakeDockerEngine.ContainerStop(ctx, id, o)
}

// Regression test for #253: all replicas shared 15 seconds of cleanup, and one that ignores SIGTERM
// takes 10 of them, so the later ones kept running.
func TestCleanupGivesEveryReplicaItsOwnTime(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng := &slowStop{fakeDockerEngine: newFakeDockerEngine()}
	eng.inspectFn = func(string, int) (types.ContainerJSON, error) {
		cancel()
		return types.ContainerJSON{}, errors.New("cancelled")
	}
	req := imageDeploy("dep-a", "aaaaaaaa")
	req.EnvVars = map[string]string{"_TAKO_REPLICAS": "3"}
	if err := newTestExecutor(eng).ExecuteDeployWithCallback(ctx, req, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(eng.deadlines) != 3 {
		t.Fatalf("cleaned up %d of 3 replicas", len(eng.deadlines))
	}
	if gap := eng.deadlines[2].Sub(eng.deadlines[0]); gap < 40*time.Millisecond {
		t.Fatalf("the last replica gets only %v more than the first, after 40ms of waiting for the others", gap)
	}
}
