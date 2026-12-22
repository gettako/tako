package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/volume"
)

const statefulStack = "services:\n  db:\n    image: postgres:17\n    volumes: ['pgdata:/var/lib/postgresql/data']\nvolumes:\n  pgdata:\n"

func composeVolume(name, key string) *volume.Volume {
	return &volume.Volume{Name: name, Labels: map[string]string{composeVolumeLabel: key}}
}

func mounts(state, project, service, vol string) types.Container {
	return types.Container{
		ID: project + service, Names: []string{"/" + project + "-" + service + "-1"}, State: state,
		Labels: map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": service},
		Mounts: []types.MountPoint{{Type: mount.TypeVolume, Name: vol}},
	}
}

// deployVolumeStack deploys content as the service "shop" and returns whether Compose ran, and the log.
func deployVolumeStack(t *testing.T, eng *fakeDockerEngine, contents ...string) (ran int, log string, err error) {
	t.Helper()
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	e := newTestExecutor(eng)
	e.composeRunner = func(context.Context, string, []string, func(string)) error { ran++; return nil }
	for _, content := range contents {
		err = e.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "dep", ServiceId: "srv", ServiceName: "shop",
			EnvVars: map[string]string{"_TAKO_COMPOSE_FILE": content},
		}, func(c *takov1.DeployLogChunk) { log += c.GetMessage() + "\n" })
	}
	return ran, log, err
}

// #242: a service that was split or created again started on an empty database.
func TestStackDoesNotStartEmptyNextToItsOldData(t *testing.T) {
	eng := newFakeDockerEngine()
	eng.volumes = []*volume.Volume{composeVolume("tako-app-old_pgdata", "pgdata"), composeVolume("tako-app-old_cache", "cache")}
	eng.containers = []types.Container{mounts("exited", "tako-app-old", "db", "tako-app-old_pgdata")}

	ran, log, err := deployVolumeStack(t, eng, statefulStack)
	if err == nil || ran != 0 {
		t.Fatalf("compose ran %d times, err = %v", ran, err)
	}
	for _, want := range []string{"tako-app-old_pgdata", `"external: true"`, `"name: tako-app-shop_pgdata"`} {
		if !strings.Contains(log, want) {
			t.Errorf("the log does not say %s:\n%s", want, log)
		}
	}
	if strings.Contains(log, "cache") {
		t.Errorf("the log names a volume this stack does not have:\n%s", log)
	}

	// Either answer in the compose file lets it through.
	for _, choice := range []string{"    name: tako-app-old_pgdata\n    external: true\n", "    name: tako-app-shop_pgdata\n"} {
		if ran, log, err := deployVolumeStack(t, eng, statefulStack+choice); err != nil || ran != 1 {
			t.Errorf("with %q: ran %d, err = %v\n%s", choice, ran, err, log)
		}
	}
}

func TestStackStartsWhenNoDataIsLeftBehind(t *testing.T) {
	old := composeVolume("tako-app-other_pgdata", "pgdata")
	for name, c := range map[string]struct {
		volumes    []*volume.Volume
		containers []types.Container
		warn       bool
	}{
		"new node":         {},
		"redeploy":         {volumes: []*volume.Volume{old, composeVolume("tako-app-shop_pgdata", "pgdata")}},
		"unrelated volume": {volumes: []*volume.Volume{composeVolume("tako-app-other_data", "data")}},
		"in use elsewhere": {volumes: []*volume.Volume{old}, containers: []types.Container{mounts("running", "tako-app-other", "db", "tako-app-other_pgdata")}, warn: true},
	} {
		t.Run(name, func(t *testing.T) {
			eng := newFakeDockerEngine()
			eng.volumes, eng.containers = c.volumes, c.containers
			ran, log, err := deployVolumeStack(t, eng, statefulStack)
			if err != nil || ran != 1 {
				t.Fatalf("ran %d, err = %v\n%s", ran, err, log)
			}
			if warned := strings.Contains(log, "tako-app-other_pgdata"); warned != c.warn {
				t.Errorf("warned = %v, want %v\n%s", warned, c.warn, log)
			}
		})
	}
}

func TestStackDoesNotStartWhenVolumesCannotBeListed(t *testing.T) {
	eng := newFakeDockerEngine()
	eng.volumeErr = errors.New("daemon is gone")
	if ran, _, err := deployVolumeStack(t, eng, statefulStack); err == nil || ran != 0 {
		t.Errorf("ran %d, err = %v", ran, err)
	}
}

func TestRemovedServiceNamesTheDataItLeaves(t *testing.T) {
	eng := newFakeDockerEngine()
	eng.volumes = []*volume.Volume{composeVolume("tako-app-shop_pgdata", "pgdata")}
	eng.containers = []types.Container{
		mounts("running", "tako-app-shop", "db", "tako-app-shop_pgdata"),
		mounts("running", "tako-app-shop", "db-replica", "shared"),
		mounts("running", "tako-app-shop", "web", "shared"),
	}
	both := "services:\n  db: {image: postgres}\n  db-replica: {image: postgres}\n  web: {image: nginx}\n"
	_, log, err := deployVolumeStack(t, eng, both, "services:\n  web: {image: nginx}\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "tako-app-shop_pgdata") || strings.Contains(log, "shared") {
		t.Errorf("log:\n%s", log)
	}
}
