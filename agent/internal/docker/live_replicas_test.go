package docker

import (
	"slices"
	"testing"

	"github.com/docker/docker/api/types"
)

func TestLiveReplicas(t *testing.T) {
	c := func(name, service, commit, state string, created int64) types.Container {
		return types.Container{Names: []string{"/" + name}, State: state, Created: created, Labels: map[string]string{"tako.service.name": service, "tako.commit.prefix": commit}}
	}
	all := []types.Container{
		c("tako-app-web-r2-bbbbbbbb", "web-r2", "bbbbbbbb", "running", 20),
		c("tako-app-web-r2-aaaaaaaa", "web-r2", "aaaaaaaa", "running", 10),
		c("tako-app-api-bbbbbbbb-r1", "api", "bbbbbbbb", "running", 20),
		c("tako-app-api-bbbbbbbb-r0", "api", "bbbbbbbb", "running", 21),
		c("tako-app-api-bbbbbbbb-r2", "api", "bbbbbbbb", "exited", 22),
		c("tako-app-api-aaaaaaaa-r0", "api", "aaaaaaaa", "running", 10),
		c("tako-app-down-bbbbbbbb", "down", "bbbbbbbb", "exited", 20),
		c("tako-app-down-aaaaaaaa", "down", "aaaaaaaa", "exited", 10),
	}
	for slug, want := range map[string][]string{
		"web-r2": {"tako-app-web-r2-bbbbbbbb"},
		"api":    {"tako-app-api-bbbbbbbb-r0", "tako-app-api-bbbbbbbb-r1"},
		"down":   {"tako-app-down-bbbbbbbb"},
		"none":   nil,
	} {
		if got := liveReplicas(all, slug); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", slug, got, want)
		}
	}
}
