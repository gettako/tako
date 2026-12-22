package deploy

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gettako.dev/tako/agent/internal/traefik"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/go-connections/nat"
)

func noLog(string, string, bool) {}

func TestReleaseHostPortLeavesServicesWithALongerName(t *testing.T) {
	eng := newFakeDockerEngine()
	eng.containers = []types.Container{{
		ID: "api", Names: []string{"/tako-app-web-api-11111111"}, Ports: []types.Port{{PublicPort: 8080}},
		Labels: map[string]string{"tako.service.id": "srv-api", "tako.service.name": "web-api"},
	}}
	newTestExecutor(eng).releaseServiceHostPort(context.Background(), "srv-web", "web", "tako-app-web-22222222", 8080, noLog)
	if len(eng.stoppedIDs)+len(eng.removedIDs)+len(eng.createdNames) != 0 {
		t.Fatalf("web-api was touched: stopped %v, removed %v", eng.stoppedIDs, eng.removedIDs)
	}
}

func TestReleaseHostPortKeepsTheContainerConfig(t *testing.T) {
	eng := newFakeDockerEngine()
	eng.containers = []types.Container{{
		ID: "old", Names: []string{"/tako-app-web-11111111"}, Ports: []types.Port{{PublicPort: 8080}},
		Labels: map[string]string{"tako.service.id": "srv-web"},
	}}
	eng.inspectFn = func(string, int) (types.ContainerJSON, error) {
		return types.ContainerJSON{
			ContainerJSONBase: &types.ContainerJSONBase{Image: "sha256:web", HostConfig: &container.HostConfig{
				Binds:     []string{"tako-web-data:/data"},
				Resources: container.Resources{Memory: 1 << 20},
				PortBindings: nat.PortMap{
					"80/tcp":  {{HostPort: "8080"}},
					"443/tcp": {{HostPort: "8443"}},
				},
			}},
			Config: &container.Config{Image: "web"},
			Mounts: []types.MountPoint{
				{Type: mount.TypeVolume, Name: "tako-web-data", Destination: "/data"},
				{Type: mount.TypeVolume, Name: "anonymous", Destination: "/cache"},
			},
		}, nil
	}
	newTestExecutor(eng).releaseServiceHostPort(context.Background(), "srv-web", "web", "tako-app-web-22222222", 8080, noLog)
	if len(eng.createdHosts) != 1 {
		t.Fatalf("recreated %d containers, want 1", len(eng.createdHosts))
	}
	got := eng.createdHosts[0]
	if !slices.Equal(got.Binds, []string{"tako-web-data:/data", "anonymous:/cache"}) || got.Memory != 1<<20 {
		t.Errorf("lost volumes or limits: binds %v, memory %d", got.Binds, got.Memory)
	}
	if len(got.PortBindings) != 1 || len(got.PortBindings["443/tcp"]) != 1 {
		t.Errorf("port bindings = %v, want only 8443", got.PortBindings)
	}
}

func TestPruneKeepsTheLiveRevisionWhenTimesTie(t *testing.T) {
	eng := newFakeDockerEngine()
	for _, commit := range []string{"11111111", "88888888", "99999999"} {
		eng.containers = append(eng.containers, types.Container{
			ID: commit, Names: []string{"/tako-app-web-" + commit}, Created: 100,
			Labels: map[string]string{"tako.service.id": "srv-web", "tako.commit.prefix": commit},
		})
	}
	newTestExecutor(eng).pruneOldDeployments(context.Background(), &takov1.DeployRequest{ServiceId: "srv-web", ServiceName: "web"}, "11111111", t.TempDir(), noLog)
	if !slices.Equal(eng.removedIDs, []string{"88888888"}) {
		t.Fatalf("removed %v, want only 88888888", eng.removedIDs)
	}
}

func TestDeployFailsWhenTheRouteCannotBeWritten(t *testing.T) {
	for name, domain := range map[string]string{"canonical": "web.example.com", "preview": "web.1.2.3.4.sslip.io"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(dir, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dir)
			eng := newFakeDockerEngine()
			var steps []string
			err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-1", ServiceId: "srv-web", ServiceName: "web", Image: "nginx", CommitHash: "11111111", Domains: []string{domain},
			}, func(c *takov1.DeployLogChunk) { steps = append(steps, c.GetStep()) })
			if err == nil || !strings.Contains(err.Error(), "route") {
				t.Fatalf("err = %v, want a route error", err)
			}
			if slices.Contains(steps, "Live") {
				t.Error("the deploy reported Live")
			}
			for _, id := range eng.createdNames {
				if !slices.Contains(eng.removedIDs, id) {
					t.Errorf("container %s was left behind", id)
				}
			}
		})
	}
}

func TestDeployDuringMaintenanceKeepsPreviewsClosed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dir)
	eng := newFakeDockerEngine()
	eng.containers = []types.Container{{ID: "new", Names: []string{"/tako-app-web-11111111"}, Labels: map[string]string{"tako.service.id": "srv-web"}}}
	err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
		DeploymentId: "dep-1", ServiceId: "srv-web", ServiceName: "web", Image: "nginx", CommitHash: "11111111",
		Domains: []string{"web.1.2.3.4.sslip.io"}, EnvVars: map[string]string{"TAKO_MAINTENANCE_MODE": "true"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, config := range []string{"web", "web-11111111"} {
		if _, err := os.Stat(filepath.Join(dir, config+".yml")); err != nil {
			t.Fatal(err)
		}
		if hosts := traefik.ServerHosts(dir, config); len(hosts) != 0 {
			t.Errorf("%s.yml serves %v during maintenance", config, hosts)
		}
	}
}

func TestCloneRepoChecksOutThePinnedCommitOrFails(t *testing.T) {
	origin := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", origin, "-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "trunk")
	git("commit", "-q", "--allow-empty", "-m", "one")
	first := git("rev-parse", "HEAD")
	git("commit", "-q", "--allow-empty", "-m", "two")
	tip := git("rev-parse", "HEAD")

	for commit, want := range map[string]string{first: first, first[:8]: first, tip: tip, "": tip, "main": tip} {
		got, err := cloneRepo(context.Background(), "file://"+origin, "trunk", commit, filepath.Join(t.TempDir(), "c"), noLog)
		if err != nil || got != want {
			t.Errorf("commit %q: built %s, %v; want %s", commit, got, err, want)
		}
	}
	gone := strings.Repeat("ab", 20)
	if got, err := cloneRepo(context.Background(), "file://"+origin, "trunk", gone, filepath.Join(t.TempDir(), "c"), noLog); err == nil {
		t.Errorf("a missing commit built %s", got)
	}
}

func TestDeployWaitsAsLongAsTheConfiguredHealthCheck(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	eng := newFakeDockerEngine()
	eng.inspectFn = func(_ string, call int) (types.ContainerJSON, error) {
		status := "starting"
		if call >= 70 {
			status = "healthy"
		}
		return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{State: &types.ContainerState{Running: true, Health: &types.Health{Status: status}}}}, nil
	}
	err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
		DeploymentId: "dep-1", ServiceId: "srv-web", ServiceName: "web", Image: "nginx", CommitHash: "11111111",
		EnvVars: map[string]string{"TAKO_HEALTHCHECK_PATH": "/", "TAKO_HEALTHCHECK_INITIAL_DELAY": "60"},
	}, nil)
	if err != nil {
		t.Fatalf("a service with an initial delay of 60s that is healthy after 70s failed: %v", err)
	}
}

func TestFailedComposeDeployKeepsTheFilesOfTheRunningStack(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", base)
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	var upErr error
	ex := &Executor{composeRunner: func(context.Context, string, []string, func(string)) error { return upErr }}
	deploy := func(service, compose, repo, value string) error {
		env := map[string]string{"_TAKO_COMPOSE_FILE": compose, "VALUE": value}
		if compose == "" {
			env["_TAKO_COMPOSE_FROM_GIT"] = "1"
		}
		return ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{DeploymentId: "dep-1", ServiceName: service, Repository: repo, EnvVars: env}, nil)
	}
	files := func() string {
		a, _ := os.ReadFile(filepath.Join(base, "tako-app-stack", "compose.yml"))
		b, _ := os.ReadFile(filepath.Join(base, "tako-app-stack", ".env"))
		return string(a) + string(b)
	}
	const good = "services:\n  web:\n    image: nginx\n"
	if err := deploy("stack", good, "", "one"); err != nil {
		t.Fatal(err)
	}
	want := files()
	if err := deploy("stack", "", filepath.Join(base, "no-such-repo"), "two"); err == nil {
		t.Fatal("a missing repository deployed")
	}
	if got := files(); got != want {
		t.Fatalf("after a failed checkout:\n%s\nwant:\n%s", got, want)
	}
	upErr = os.ErrInvalid
	if err := deploy("stack", "services:\n  web:\n    image: broken\n", "", "two"); err == nil {
		t.Fatal("a failed up deployed")
	}
	if got := files(); got != want {
		t.Fatalf("after a failed up:\n%s\nwant:\n%s", got, want)
	}

	if err := deploy("fresh", "", filepath.Join(base, "no-such-repo"), ""); err == nil {
		t.Fatal("a missing repository deployed")
	}
	if _, err := os.Stat(filepath.Join(base, "tako-app-fresh", "compose.yml")); !os.IsNotExist(err) {
		t.Fatal("a first deploy that never got a compose file left an empty one behind")
	}
}
