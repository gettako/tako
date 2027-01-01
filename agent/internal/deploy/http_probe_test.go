package deploy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/network"
)

// #510: traefik/whoami has no shell, so the check inside the container could never pass.
func TestImageWithoutProbeToolsIsCheckedByTheAgent(t *testing.T) {
	noShell := func(string) bool { return true }
	noClient := func(p string) bool { return strings.HasSuffix(p, "/wget") || strings.HasSuffix(p, "/curl") }
	for _, tc := range []struct {
		name      string
		missing   func(string) bool
		status    int
		env       map[string]string
		inside    bool
		wantError string
	}{
		{name: "no shell", missing: noShell, status: 200},
		{name: "a shell without wget and curl", missing: noClient, status: 302},
		{name: "the app answers an error", missing: noShell, status: 500, wantError: "GET /up on port"},
		{name: "only curl", missing: func(p string) bool { return p != "/bin/sh" && p != "/usr/bin/curl" }, status: 500, inside: true},
		{name: "wget in a folder of PATH", missing: func(p string) bool { return p != "/bin/sh" && p != "/tools/wget" }, status: 500, env: map[string]string{"PATH": "/tools"}, inside: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			var gotHost string
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotHost = r.Host
				w.WriteHeader(tc.status)
			}))
			defer app.Close()
			u, _ := url.Parse(app.URL)
			port, _ := strconv.Atoi(u.Port())

			eng := newFakeDockerEngine()
			eng.missingPaths = tc.missing
			eng.inspectFn = func(id string, _ int) (types.ContainerJSON, error) {
				state := &types.ContainerState{Running: true}
				if tc.inside {
					state.Health = &types.Health{Status: "healthy"}
				}
				return types.ContainerJSON{
					ContainerJSONBase: &types.ContainerJSONBase{ID: id, State: state},
					NetworkSettings: &types.NetworkSettings{Networks: map[string]*network.EndpointSettings{
						"tako-network": {IPAddress: u.Hostname()},
					}},
				}, nil
			}
			env := map[string]string{"TAKO_HEALTHCHECK_PATH": "/up", "_TAKO_REPLICAS": "2"}
			for k, v := range tc.env {
				env[k] = v
			}
			err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-1", ServiceId: "srv-1", ServiceName: "web", CommitHash: "11223344",
				Image: "traefik/whoami", Ports: []int32{int32(port)}, EnvVars: env,
			}, nil)
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("err = %v, want %q", err, tc.wantError)
			}
			last := eng.createdConfigs[len(eng.createdConfigs)-1]
			if inside := last.Healthcheck != nil; inside != tc.inside {
				t.Errorf("check inside the container = %v, want %v", inside, tc.inside)
			}
			wantCreates := 3 // the first one again, without the check that cannot run
			if tc.inside {
				wantCreates = 2
			}
			if len(eng.createdConfigs) != wantCreates {
				t.Errorf("created %d containers, want %d", len(eng.createdConfigs), wantCreates)
			}
			if !tc.inside && gotHost != "127.0.0.1:"+u.Port() {
				t.Errorf("host = %q", gotHost)
			}
		})
	}
}

// #624: Docker reports a container that waits for its next restart as running, without an address.
func TestAgentCheckNamesTheCrashAndNotTheNetwork(t *testing.T) {
	const noAddress = "no address on tako-network"
	for _, tc := range []struct {
		name     string
		inspect  func(call int) (restarts int, state types.ContainerState)
		want     string
		dontWant string
	}{
		{"keeps crashing", func(call int) (int, types.ContainerState) {
			return call + 1, types.ContainerState{Running: true, Restarting: true, ExitCode: 1}
		}, "exited during the health check (restart count 35)", noAddress},
		{"crashed once and then did not answer", func(call int) (int, types.ContainerState) {
			return 1, types.ContainerState{Running: true, Restarting: call == 0}
		}, "exited during the health check (restart count 1), see its last output in the log. Last check: the container has " + noAddress, ""},
		{"stays up without an address", func(int) (int, types.ContainerState) {
			return 0, types.ContainerState{Running: true}
		}, "within timeout: the container has " + noAddress, "exited"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			eng := newFakeDockerEngine()
			eng.missingPaths = func(string) bool { return true }
			eng.inspectFn = func(id string, call int) (types.ContainerJSON, error) {
				restarts, state := tc.inspect(call)
				return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{ID: id, RestartCount: restarts, State: &state}}, nil
			}
			err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-1", ServiceId: "srv-1", ServiceName: "web", CommitHash: "11223344",
				Image: "traefik/whoami", Ports: []int32{80}, EnvVars: map[string]string{"TAKO_HEALTHCHECK_PATH": "/up", "TAKO_HEALTHCHECK_INTERVAL": "1", "TAKO_HEALTHCHECK_RETRIES": "1"},
			}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) || tc.dontWant != "" && strings.Contains(err.Error(), tc.dontWant) {
				t.Fatalf("err = %v, want %q and not %q", err, tc.want, tc.dontWant)
			}
		})
	}
}

// #632: without a health check path, a container that crashed at once was live after a second.
func TestDeployWithoutAPathFailsWhenTheContainerKeepsRestarting(t *testing.T) {
	up, waiting := types.ContainerState{Running: true}, types.ContainerState{Running: true, Restarting: true, ExitCode: 1}
	for _, tc := range []struct {
		name    string
		inspect func(call int) (restarts int, state types.ContainerState)
		looks   int // how often a deploy that passes looks at the container
	}{
		{"waits for its next restart", func(call int) (int, types.ContainerState) { return call + 1, waiting }, 0},
		{"is only ever seen running between restarts", func(call int) (int, types.ContainerState) { return 1 + call/4, up }, 0},
		{"restarts at every look", func(call int) (int, types.ContainerState) { return call, up }, 0},
		{"restarts until its database answers", func(call int) (int, types.ContainerState) {
			if call < 20 {
				return call + 1, waiting
			}
			return 20, up
		}, 20 + composeStableProbes},
		{"never restarts", func(int) (int, types.ContainerState) { return 0, up }, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			eng := newFakeDockerEngine()
			looks := 0
			eng.inspectFn = func(id string, call int) (types.ContainerJSON, error) {
				looks = call + 1
				restarts, state := tc.inspect(call)
				return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{ID: id, RestartCount: restarts, State: &state}}, nil
			}
			err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-1", ServiceId: "srv-1", ServiceName: "web", CommitHash: "11223344",
				Image: "traefik/whoami", Ports: []int32{80},
			}, nil)
			if tc.looks == 0 {
				if err == nil || !strings.Contains(err.Error(), "exited during the health check (restart count") {
					t.Fatalf("err = %v, want the restarts as the reason", err)
				}
				return
			}
			if err != nil || looks != tc.looks {
				t.Fatalf("err = %v after %d looks, want none after %d", err, looks, tc.looks)
			}
		})
	}
}

// #624: Docker calls a container unhealthy as soon as it exits, before any check ran.
func TestDeployWithAPathNamesTheCrash(t *testing.T) {
	state := func(health string, restarting bool) types.ContainerState {
		return types.ContainerState{Running: true, Restarting: restarting, Health: &types.Health{Status: health}}
	}
	for _, tc := range []struct {
		name    string
		inspect func(call int) (restarts int, state types.ContainerState)
		want    string // "" when the deploy passes
	}{
		{"keeps crashing", func(call int) (int, types.ContainerState) {
			return call + 1, state("unhealthy", true)
		}, "exited during the health check (restart count 35)"},
		{"restarts until its database answers", func(call int) (int, types.ContainerState) {
			if call < 5 {
				return call + 1, state("unhealthy", true)
			}
			return 5, state("healthy", false)
		}, ""},
		{"stays up and fails the check", func(int) (int, types.ContainerState) {
			return 0, state("unhealthy", false)
		}, "reported unhealthy status"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			eng := newFakeDockerEngine()
			eng.inspectFn = func(id string, call int) (types.ContainerJSON, error) {
				restarts, state := tc.inspect(call)
				return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{ID: id, RestartCount: restarts, State: &state}}, nil
			}
			err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-1", ServiceId: "srv-1", ServiceName: "web", CommitHash: "11223344",
				Image: "traefik/whoami", Ports: []int32{80}, EnvVars: map[string]string{"TAKO_HEALTHCHECK_PATH": "/up", "TAKO_HEALTHCHECK_INTERVAL": "1", "TAKO_HEALTHCHECK_RETRIES": "1"},
			}, nil)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
