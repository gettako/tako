package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestADeployNeedsFreeDiskAndMemory(t *testing.T) {
	measure := freeResources
	t.Cleanup(func() { freeResources = measure })
	limits := map[string]string{"_TAKO_MIN_FREE_DISK_MB": "1024", "_TAKO_MIN_FREE_MEMORY_MB": "100"}
	for name, c := range map[string]struct {
		disk, memory uint64
		err          error
		env          map[string]string
		refused      string
	}{
		"enough":            {disk: 1024, memory: 100, env: limits},
		"disk":              {disk: 1023, memory: 5000, env: limits, refused: "1023 MB of disk free, and a deployment needs at least 1024 MB"},
		"memory":            {disk: 5000, memory: 99, env: limits, refused: "99 MB of memory free, and a deployment needs at least 100 MB"},
		"no limits":         {env: map[string]string{}},
		"only memory":       {memory: 100, env: map[string]string{"_TAKO_MIN_FREE_DISK_MB": "0", "_TAKO_MIN_FREE_MEMORY_MB": "100"}},
		"cannot be checked": {err: errors.New("no /proc"), env: limits},
		"compose":           {disk: 1, memory: 5000, env: map[string]string{"_TAKO_MIN_FREE_DISK_MB": "2", "_TAKO_COMPOSE_FILE": "services: {}"}, refused: "1 MB of disk"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			freeResources = func(context.Context) (uint64, uint64, error) { return c.disk, c.memory, c.err }
			eng := newFakeDockerEngine()
			eng.pullErr = errors.New("the pull started")
			var refusal *takov1.DeployLogChunk
			err := newTestExecutor(eng).ExecuteDeployWithCallback(t.Context(), &takov1.DeployRequest{
				DeploymentId: "d", ServiceId: "s", ServiceName: "web", Image: "web", EnvVars: c.env,
			}, func(chunk *takov1.DeployLogChunk) {
				if chunk.Step == resourcesStep && chunk.IsError {
					refusal = chunk
				}
			})
			if c.refused == "" {
				if refusal != nil || err == nil || !strings.Contains(err.Error(), "the pull started") {
					t.Fatalf("%v %v", refusal, err)
				}
				return
			}
			if refusal == nil || !strings.Contains(refusal.Message, c.refused) || !refusal.PreviousUntouched || !PreviousUntouched(err) {
				t.Fatalf("%v %v", refusal, err)
			}
		})
	}
	freeResources = measure
	if disk, memory, err := freeResources(t.Context()); err != nil || disk == 0 || memory == 0 {
		t.Errorf("this machine has %d MB and %d MB: %v", disk, memory, err)
	}
}
