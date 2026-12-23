package deploy

import (
	"context"
	"slices"
	"testing"

	"github.com/docker/docker/api/types"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// Two database servers on one data volume corrupt it, and one name must not lead to both.
func TestDatabaseRedeployNeverRunsTwoServersOnTheSameData(t *testing.T) {
	for name, c := range map[string]struct {
		image         string
		failing, gone bool
	}{
		"healthy": {image: "postgres:17", gone: true},
		"failing": {image: "postgres:17", failing: true},
		// Not recognised as Postgres, so its data is not on a volume the new container has.
		"no shared volume": {image: "pgvector/pgvector:pg17"},
	} {
		t.Run(name, func(t *testing.T) {
			failing := c.failing
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			eng := newFakeDockerEngine()
			eng.containers = []types.Container{
				{ID: "old", Names: []string{"/tako-app-shop-11111111"}, State: "running", Labels: map[string]string{"tako.service.id": "srv", "tako.service.name": "shop"}},
				{ID: "other", Names: []string{"/tako-app-shop-api-22222222"}, State: "running", Labels: map[string]string{"tako.service.id": "srv-2", "tako.service.name": "shop-api"}},
			}
			eng.inspectFn = func(id string, _ int) (types.ContainerJSON, error) {
				if !slices.Contains(eng.stoppedIDs, "old") {
					t.Error("the new container runs next to the old one")
				}
				status := "healthy"
				if failing {
					status = "unhealthy"
				}
				return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{ID: id, State: &types.ContainerState{Running: true, Health: &types.Health{Status: status}}}}, nil
			}
			err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-33333333", ServiceId: "srv", ServiceName: "shop", Image: c.image, Ports: []int32{5432},
				EnvVars: map[string]string{"_TAKO_SERVICE_TYPE": "database"},
			}, nil)
			if (err != nil) != failing {
				t.Fatalf("deploy: %v", err)
			}
			if back := slices.Contains(eng.startedIDs, "old"); back != failing {
				t.Errorf("old container started again = %v, want %v", back, failing)
			}
			if gone := slices.Contains(eng.removedIDs, "old"); gone != c.gone {
				t.Errorf("old container removed = %v, want %v", gone, c.gone)
			}
			if slices.Contains(eng.stoppedIDs, "other") || slices.Contains(eng.removedIDs, "other") {
				t.Error("the container of another service was touched")
			}
			if got := eng.createdNetworks[0].EndpointsConfig["tako-network"].Aliases; !slices.Equal(got, []string{"tako-app-shop"}) {
				t.Errorf("aliases = %v", got)
			}
		})
	}
}
