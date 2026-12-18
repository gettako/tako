package daemon_test

import (
	"testing"

	"gettako.dev/tako/agent/internal/daemon"
	"github.com/docker/docker/api/types"
)

func TestIngressStatusFromContainers(t *testing.T) {
	traefik := func(state string) []types.Container {
		return []types.Container{{Names: []string{"/tako-agent"}, State: "running"}, {Names: []string{"/tako-traefik"}, State: state}}
	}
	agentOnly := []types.Container{{Names: []string{"/tako-agent"}, State: "running"}}

	cases := []struct {
		name     string
		all      []types.Container
		disabled bool
		want     string
	}{
		{"traefik running", traefik("running"), false, "active"},
		{"traefik running after enabling later", traefik("running"), true, "active"},
		{"worker installed with --no-traefik", agentOnly, true, "disabled"},
		{"traefik crash-looping on a port conflict", traefik("restarting"), false, "degraded"},
		{"traefik exited", traefik("exited"), false, "degraded"},
		{"traefik expected but missing", agentOnly, false, "degraded"},
	}
	for _, c := range cases {
		if got := daemon.IngressStatusFromContainers(c.all, c.disabled); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}
