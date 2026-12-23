package deploy

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/mount"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

const anonymousVolume = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// Where the data of a database is mounted. #387: PostgreSQL 18 moved it. #388: images with an
// unknown name got no volume, so services that run one have their data in an anonymous volume.
func TestDatabaseDataVolume(t *testing.T) {
	anonymous := func(target string) []types.MountPoint {
		return []types.MountPoint{{Type: mount.TypeVolume, Name: anonymousVolume, Destination: target}}
	}
	for name, c := range map[string]struct {
		image, dbType, imagePGData, userPGData, volumes string
		old                                             []types.MountPoint
		want                                            []string
	}{
		"postgres 17":      {image: "postgres:17", imagePGData: "/var/lib/postgresql/data", want: []string{"tako-data-shop:/var/lib/postgresql/data"}},
		"postgres 19":      {image: "postgres:latest", imagePGData: "/var/lib/postgresql/19/docker", want: []string{"tako-data-shop:/var/lib/postgresql"}},
		"postgres unknown": {image: "postgres:latest", want: []string{"tako-data-shop:/var/lib/postgresql/data"}},
		"postgres 19 with the data directory of 17": {
			image: "postgres:latest", imagePGData: "/var/lib/postgresql/19/docker", userPGData: "/var/lib/postgresql/data/pg",
			want: []string{"tako-data-shop:/var/lib/postgresql/data"},
		},
		"postgres 19 with its own volume": {
			image: "postgres:latest", imagePGData: "/var/lib/postgresql/19/docker", volumes: `[{"source":"mine","target":"/var/lib/postgresql"}]`,
			want: []string{"mine:/var/lib/postgresql"},
		},
		"unknown name, known type": {image: "pgvector/pgvector:pg17", dbType: "postgresql", imagePGData: "/var/lib/postgresql/data", want: []string{"tako-data-shop:/var/lib/postgresql/data"}},
		"percona":                  {image: "percona:8", dbType: "mysql", want: []string{"tako-data-shop:/var/lib/mysql"}},
		"data in an anonymous volume": {
			image: "timescale/timescaledb:latest-pg17", dbType: "postgresql", imagePGData: "/var/lib/postgresql/data",
			old: anonymous("/var/lib/postgresql/data"), want: []string{anonymousVolume + ":/var/lib/postgresql/data"},
		},
		"anonymous volume of an unknown engine": {image: "clickhouse", old: anonymous("/var/lib/clickhouse"), want: []string{anonymousVolume + ":/var/lib/clickhouse"}},
		"anonymous volume next to the data volume": {
			image: "mongo:8", old: append(anonymous("/data/configdb"), types.MountPoint{Type: mount.TypeVolume, Name: "tako-data-shop", Destination: "/data/db"}),
			want: []string{anonymousVolume + ":/data/configdb", "tako-data-shop:/data/db"}, // #395
		},
		// PGDATA was removed since: the named volume has the data, not the parent the image declares.
		"anonymous volume where the data volume goes now": {
			image: "postgres:latest", imagePGData: "/var/lib/postgresql/19/docker",
			old:  append(anonymous("/var/lib/postgresql"), types.MountPoint{Type: mount.TypeVolume, Name: "tako-data-shop", Destination: "/var/lib/postgresql/data"}),
			want: []string{"tako-data-shop:/var/lib/postgresql"},
		},
		"own volume where an anonymous one was": {
			image: "mongo:8", volumes: `[{"source":"mine","target":"/data/configdb"}]`,
			old:  append(anonymous("/data/configdb"), types.MountPoint{Type: mount.TypeVolume, Name: "tako-data-shop", Destination: "/data/db"}),
			want: []string{"mine:/data/configdb", "tako-data-shop:/data/db"},
		},
		"named volume no longer configured": {
			image: "clickhouse", old: []types.MountPoint{{Type: mount.TypeVolume, Name: "mine", Destination: "/var/lib/clickhouse"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			eng := newFakeDockerEngine()
			if c.imagePGData != "" {
				eng.cachedImages[c.image] = true
				eng.imageEnv = []string{"PGDATA=" + c.imagePGData}
			}
			if c.old != nil {
				service := map[string]string{"tako.service.id": "srv"}
				eng.containers = []types.Container{
					{ID: "older", Names: []string{"/tako-app-shop-00000000"}, State: "exited", Created: 1, Labels: service},
					{ID: "other", Names: []string{"/tako-app-api-1"}, State: "running", Created: 9, Labels: map[string]string{"tako.service.id": "srv-2"}, Mounts: []types.MountPoint{{Type: mount.TypeVolume, Name: strings.Repeat("f", 64), Destination: "/other"}}},
					{ID: "live", Names: []string{"/tako-app-shop-11111111"}, State: "running", Created: 2, Labels: service, Mounts: c.old},
					{ID: "failed", Names: []string{"/tako-app-shop-22222222"}, State: "exited", Created: 3, Labels: service},
				}
			}
			env := map[string]string{"_TAKO_SERVICE_TYPE": "database", "_TAKO_DATABASE_TYPE": c.dbType, "_TAKO_VOLUMES": c.volumes}
			if c.userPGData != "" {
				env["PGDATA"] = c.userPGData
			}
			if err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-33333333", ServiceId: "srv", ServiceName: "shop", Image: c.image, Ports: []int32{5432}, EnvVars: env,
			}, nil); err != nil {
				t.Fatal(err)
			}
			if got := eng.createdHosts[0].Binds; !slices.Equal(got, c.want) {
				t.Errorf("binds = %v, want %v", got, c.want)
			}
		})
	}
}

// #388: the pgvector image has neither nc nor a shell with /dev/tcp, so only pg_isready can pass.
func TestDatabaseProbeFollowsTheServiceType(t *testing.T) {
	for _, c := range []struct{ image, dbType, want string }{
		{"pgvector/pgvector:pg17", "postgresql", "pg_isready"},
		{"percona:8", "mysql", "mysqladmin"},
		{"mariadb:11", "", "mariadb-admin"}, // no mysqladmin since 11
		{"eqalpha/keydb", "redis", "redis-cli"},
		{"acme/docdb", "mongodb", "mongosh"},
		{"clickhouse", "", "bash -c"},
	} {
		h, _ := buildContainerHealthConfig(c.image, map[string]string{"_TAKO_SERVICE_TYPE": "database", "_TAKO_DATABASE_TYPE": c.dbType}, 5432)
		if got := strings.Join(h.Test, " "); !strings.Contains(got, c.want) {
			t.Errorf("%s: probe %q has no %s", c.image, got, c.want)
		} else if c.dbType != "" && !strings.Contains(got, "nc -z") {
			t.Errorf("%s: %q does not fall back to the port, which used to pass without the client", c.image, got)
		}
	}
}

// #387: the reason was only in the output of a container that the failed deploy removes.
func TestFailedHealthCheckShowsTheOutputOfTheContainer(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	eng := newFakeDockerEngine()
	eng.containerLogs = map[string]string{"tako-app-shop-33333333": "there appears to be PostgreSQL data in /var/lib/postgresql"}
	eng.inspectFn = func(id string, _ int) (types.ContainerJSON, error) {
		return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{ID: id, State: &types.ContainerState{Running: true, Health: &types.Health{Status: "unhealthy"}}}}, nil
	}
	var logs []*takov1.DeployLogChunk
	err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
		DeploymentId: "dep-33333333", ServiceId: "srv", ServiceName: "shop", Image: "postgres:latest", Ports: []int32{5432},
	}, func(c *takov1.DeployLogChunk) { logs = append(logs, c) })
	if err == nil {
		t.Fatal("the deploy passed")
	}
	shown := slices.IndexFunc(logs, func(c *takov1.DeployLogChunk) bool {
		return strings.Contains(c.Message, "appears to be PostgreSQL data")
	})
	failed := slices.IndexFunc(logs, func(c *takov1.DeployLogChunk) bool { return c.IsError })
	if shown < 0 || shown > failed { // the master stops reading at the first error
		t.Errorf("output at %d, first error at %d", shown, failed)
	}
}
