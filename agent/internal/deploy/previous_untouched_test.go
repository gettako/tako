package deploy

import (
	"context"
	"errors"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

// #498: a failed deploy did not say whether the running version was touched, so the service was shown
// as broken while it still answered.
func TestAFailedDeploySaysWhetherItTouchedTheRunningVersion(t *testing.T) {
	const stack = "services:\n  web:\n    image: web\n"
	unhealthy := func(string, int) (types.ContainerJSON, error) {
		return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{State: &types.ContainerState{ExitCode: 1}}, Config: &container.Config{}}, nil
	}
	for name, c := range map[string]struct {
		env       map[string]string
		commit    string
		pullErr   error
		composeUp string // what Compose prints before it fails
		untouched bool
	}{
		"compose, env file missing": {
			env:       map[string]string{"_TAKO_COMPOSE_FILE": "services:\n  web:\n    image: web\n    env_file: prod.env\n"},
			untouched: true,
		},
		"compose, image not found":          {env: map[string]string{"_TAKO_COMPOSE_FILE": stack}, composeUp: "Image web Pulling", untouched: true},
		"compose, container replaced":       {env: map[string]string{"_TAKO_COMPOSE_FILE": stack}, composeUp: "Container tako-app-web-web-1  Recreate"},
		"image not found":                   {commit: "22222222", pullErr: errors.New("not found"), untouched: true},
		"new version next to the old one":   {commit: "22222222", untouched: true},
		"same version again":                {commit: "11111111"},
		"old one stopped, they share files": {commit: "22222222", env: map[string]string{"_TAKO_VOLUMES": `[{"type":"volume","source":"data","target":"/data"}]`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			eng := newFakeDockerEngine()
			eng.pullErr, eng.inspectFn = c.pullErr, unhealthy
			eng.containers = []types.Container{{
				ID: "old", Names: []string{"/tako-app-web-11111111"}, State: "running",
				Labels: map[string]string{"tako.service.id": "s", "tako.service.name": "web"},
			}}
			ex := newTestExecutor(eng)
			ex.composeRunner = func(_ context.Context, _ string, _ []string, onLine func(string)) error {
				onLine(c.composeUp)
				return errors.New("exit status 1")
			}
			var failures []*takov1.DeployLogChunk
			err := ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "d", ServiceId: "s", ServiceName: "web", Image: "web", CommitHash: c.commit, EnvVars: c.env,
			}, func(chunk *takov1.DeployLogChunk) {
				if chunk.IsError {
					failures = append(failures, chunk)
				}
			})
			if err == nil || PreviousUntouched(err) != c.untouched {
				t.Errorf("err = %v, untouched %v, want %v", err, PreviousUntouched(err), c.untouched)
			}
			if len(failures) == 0 {
				t.Fatal("no error in the log")
			}
			for _, f := range failures {
				if f.GetPreviousUntouched() != c.untouched {
					t.Errorf("%q: untouched = %v, want %v", f.GetMessage(), f.GetPreviousUntouched(), c.untouched)
				}
			}
		})
	}
}
