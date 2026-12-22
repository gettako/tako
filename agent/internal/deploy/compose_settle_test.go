package deploy

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

func composeContainer(name string, extra ...string) types.Container {
	labels := map[string]string{"com.docker.compose.project": "tako-app-stack", "com.docker.compose.service": name}
	for i := 0; i+1 < len(extra); i += 2 {
		labels[extra[i]] = extra[i+1]
	}
	return types.Container{ID: name + "-id", Names: []string{"/tako-app-stack-" + name + "-1"}, Labels: labels}
}

func inspected(restarts int, policy container.RestartPolicyMode, st types.ContainerState, health *container.HealthConfig) types.ContainerJSON {
	return types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			RestartCount: restarts, State: &st,
			HostConfig: &container.HostConfig{RestartPolicy: container.RestartPolicy{Name: policy}},
		},
		Config: &container.Config{Healthcheck: health},
	}
}

func deployStack(t *testing.T, eng *fakeDockerEngine, env map[string]string) ([]*takov1.DeployLogChunk, error) {
	t.Helper()
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	ex := newTestExecutor(eng)
	ex.composeRunner = func(context.Context, string, []string, func(string)) error { return nil }
	vars := map[string]string{"_TAKO_COMPOSE_FILE": "services:\n  web:\n    image: web\n"}
	for k, v := range env {
		vars[k] = v
	}
	var logs []*takov1.DeployLogChunk
	err := ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
		DeploymentId: "dep-1", ServiceId: "srv-1", ServiceName: "stack", EnvVars: vars,
	}, func(c *takov1.DeployLogChunk) { logs = append(logs, c) })
	return logs, err
}

// Regression test for #248: a stack was reported live right after `up -d`, whatever its containers did.
func TestComposeDeployFailsWhenAContainerDoesNotStayUp(t *testing.T) {
	stopped := time.Now().Add(time.Hour).Format(time.RFC3339Nano)
	hc := &container.HealthConfig{Interval: time.Second, Timeout: time.Second, Retries: 1}
	cases := []struct {
		name string
		want string
		web  func(call int) types.ContainerJSON
	}{
		{"exits with an error", "exited with code 3", func(int) types.ContainerJSON {
			return inspected(0, "no", types.ContainerState{Status: "exited", ExitCode: 3, FinishedAt: stopped}, nil)
		}},
		{"crashes after a while", "exited with code 1", func(call int) types.ContainerJSON {
			if call < 5 {
				return inspected(0, "no", types.ContainerState{Running: true}, nil)
			}
			return inspected(0, "no", types.ContainerState{Status: "exited", ExitCode: 1, FinishedAt: stopped}, nil)
		}},
		{"is restarting", "keeps restarting (last exit code 1)", func(int) types.ContainerJSON {
			return inspected(4, "always", types.ContainerState{Running: true, Restarting: true, ExitCode: 1}, nil)
		}},
		{"is only ever seen running between restarts", "keeps restarting", func(call int) types.ContainerJSON {
			return inspected(call/4, "always", types.ContainerState{Running: true}, nil)
		}},
		{"is unhealthy", "is unhealthy", func(int) types.ContainerJSON {
			return inspected(0, "always", types.ContainerState{Running: true, Health: &types.Health{Status: "unhealthy"}}, hc)
		}},
		{"never becomes healthy", "did not pass its health check", func(int) types.ContainerJSON {
			return inspected(0, "always", types.ContainerState{Running: true, Health: &types.Health{Status: "starting"}}, hc)
		}},
		{"was never started", "was not started", func(int) types.ContainerJSON {
			return inspected(0, "no", types.ContainerState{Status: "created"}, nil)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng := newFakeDockerEngine()
			eng.containers = []types.Container{composeContainer("db"), composeContainer("web")}
			eng.containerLogs = map[string]string{"tako-app-stack-web-1": "boot\npanic: no DATABASE_URL\n"}
			eng.inspectFn = func(id string, call int) (types.ContainerJSON, error) {
				if id == "tako-app-stack-web-1" {
					return tc.web(call), nil
				}
				return inspected(0, "always", types.ContainerState{Running: true}, nil), nil
			}
			logs, err := deployStack(t, eng, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			sawOutput, sawError := false, false
			for _, c := range logs {
				if c.GetStep() == "Live" {
					t.Fatal("a broken stack was reported live")
				}
				// The server stops reading at the first error, so the output has to come before it.
				if strings.Contains(c.GetMessage(), "panic: no DATABASE_URL") && !sawError {
					sawOutput = true
				}
				if c.GetIsError() {
					sawError = true
					if !strings.Contains(c.GetMessage(), tc.want) || !strings.Contains(c.GetMessage(), "web") {
						t.Fatalf("the error does not name the container and the reason: %q", c.GetMessage())
					}
				}
			}
			if !sawError || !sawOutput {
				t.Fatalf("error logged: %v, container output logged before it: %v", sawError, sawOutput)
			}
		})
	}
}

// Regression test for #248: the check must not turn working stacks into failed deploys.
func TestComposeDeployGoesLiveWhenItsContainersSettle(t *testing.T) {
	past := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	later := time.Now().Add(time.Hour).Format(time.RFC3339Nano)
	running := types.ContainerState{Running: true}
	cases := []struct {
		name   string
		labels []string
		env    map[string]string
		other  func(call int) types.ContainerJSON
	}{
		{name: "a finished one-shot job", other: func(int) types.ContainerJSON {
			return inspected(0, "no", types.ContainerState{Status: "exited", FinishedAt: later}, nil)
		}},
		{name: "a few restarts until the database answers", other: func(call int) types.ContainerJSON {
			return inspected(min(call, 5), "always", types.ContainerState{Running: true, Restarting: call < 5, ExitCode: 1}, nil)
		}},
		{name: "restarts from long ago", other: func(int) types.ContainerJSON {
			return inspected(40, "always", running, nil)
		}},
		{name: "a container of a one-off run", labels: []string{"com.docker.compose.oneoff", "True"}, other: func(int) types.ContainerJSON {
			return inspected(0, "no", types.ContainerState{Status: "exited", ExitCode: 1, FinishedAt: later}, nil)
		}},
		{name: "a container that stopped before the deploy", other: func(int) types.ContainerJSON {
			return inspected(0, "no", types.ContainerState{Status: "exited", ExitCode: 1, FinishedAt: past}, nil)
		}},
		{name: "a health check slower than the usual limit", other: func(call int) types.ContainerJSON {
			st := "starting"
			if call > 100 {
				st = "healthy"
			}
			return inspected(0, "always", types.ContainerState{Running: true, Health: &types.Health{Status: st}},
				&container.HealthConfig{StartPeriod: 90 * time.Second, Interval: 10 * time.Second, Timeout: 5 * time.Second, Retries: 3})
		}},
		{name: "the timing of the service's own health settings",
			env: map[string]string{"TAKO_HEALTHCHECK_PATH": "/up", "TAKO_HEALTHCHECK_INITIAL_DELAY": "120"},
			other: func(call int) types.ContainerJSON {
				return inspected(0, "always", types.ContainerState{Running: true, Restarting: call < 100}, nil)
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng := newFakeDockerEngine()
			eng.containers = []types.Container{composeContainer("web"), composeContainer("other", tc.labels...)}
			eng.inspectFn = func(id string, call int) (types.ContainerJSON, error) {
				if id == "tako-app-stack-other-1" {
					return tc.other(call), nil
				}
				return inspected(0, "always", running, nil), nil
			}
			logs, err := deployStack(t, eng, tc.env)
			if err != nil {
				t.Fatal(err)
			}
			if logs[len(logs)-1].GetStep() != "Live" {
				t.Fatalf("last step = %q", logs[len(logs)-1].GetStep())
			}
			if n := eng.inspectCalls["tako-app-stack-web-1"]; n < 10 {
				t.Fatalf("reported live after only %d looks at the containers", n)
			}
		})
	}
}

// Regression test for #248: a route target that crashed used to be reported as a routing problem.
func TestComposeDeployNamesTheCrashInsteadOfTheRoute(t *testing.T) {
	eng := newFakeDockerEngine()
	web := composeContainer("web")
	web.State = "exited"
	eng.containers = []types.Container{web}
	eng.inspectFn = func(string, int) (types.ContainerJSON, error) {
		return inspected(0, "no", types.ContainerState{Status: "exited", ExitCode: 2, FinishedAt: time.Now().Add(time.Hour).Format(time.RFC3339Nano)}, nil), nil
	}
	_, err := deployStack(t, eng, map[string]string{"_TAKO_DOMAIN_ROUTES": `[{"targetService":"web","targetPort":3000,"domains":["app.example.com"]}]`})
	if err == nil || !strings.Contains(err.Error(), "exited with code 2") {
		t.Fatalf("err = %v", err)
	}
}

// Regression test for #253: a cancel stops a compose deploy while it builds, but once containers are
// being replaced that has to finish. It then ends as cancelled and says that the new ones are there.
func TestComposeCancelStopsTheBuildButNotTheReplacement(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		stops      bool
	}{
		{"while building", "#5 [2/3] RUN make", true},
		{"while pulling", "Image web Pulling", true},
		{"while creating the network", "Network tako-app-stack_default  Creating", true},
		{"while replacing containers", "Container tako-app-stack-web-1  Recreate", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
			dyn := t.TempDir()
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dyn)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ex := newTestExecutor(newFakeDockerEngine())
			stopped := false
			ex.composeRunner = func(ctx context.Context, _ string, _ []string, onLine func(string)) error {
				onLine(tc.line)
				cancel()
				select {
				case <-ctx.Done():
					stopped = true
					return ctx.Err()
				case <-time.After(100 * time.Millisecond):
					return nil
				}
			}
			live, errorLogs := false, 0
			err := ex.ExecuteDeployWithCallback(ctx, &takov1.DeployRequest{
				DeploymentId: "dep-1", ServiceName: "stack", Domains: []string{"app.example.com"},
				EnvVars: map[string]string{"_TAKO_COMPOSE_FILE": "services:\n  web:\n    image: web\n"},
			}, func(c *takov1.DeployLogChunk) {
				live = live || c.GetStep() == "Live"
				if c.GetIsError() {
					errorLogs++
				}
			})
			if !errors.Is(err, context.Canceled) || live || errors.Is(err, ErrContainersReplaced) == tc.stops {
				t.Fatalf("err = %v, live = %v", err, live)
			}
			if errorLogs != 0 {
				t.Fatal("the master would take this error for the end of a deploy that still cleans up")
			}
			if stopped != tc.stops {
				t.Fatalf("compose stopped = %v, want %v", stopped, tc.stops)
			}
			_, statErr := os.Stat(filepath.Join(dyn, "stack.yml"))
			if routed := statErr == nil; routed == tc.stops {
				t.Fatalf("route written = %v for a cancel %s", routed, tc.name)
			}
		})
	}
}

// Regression test for #253: docker runs Compose as a child, which survived the kill and kept
// deploying while the runner waited for its output.
func TestCancelledComposeCommandTakesItsChildrenWithIt(t *testing.T) {
	bin := t.TempDir()
	pidFile := filepath.Join(bin, "pid")
	script := "#!/bin/sh\n[ \"$2\" = version ] && exit 0\nsleep 30 &\necho $! > " + pidFile + "\necho started\nwait\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if p, err := exec.LookPath("docker"); err != nil || filepath.Dir(p) != bin {
		t.Fatalf("the fake docker is not the one in PATH: %q %v", p, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	if err := defaultComposeRunner(ctx, t.TempDir(), []string{"up"}, func(string) { cancel() }); err == nil {
		t.Fatal("a cancelled command must report an error")
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Fatalf("the runner waited %v for the child of the killed command", took)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); syscall.Kill(pid, 0) == nil && !isZombie(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the child still runs")
		}
	}
}

// isZombie reports a dead process nobody has reaped, as happens in a container without an init.
func isZombie(pid int) bool {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return err == nil && strings.Contains(string(raw), ") Z ")
}
