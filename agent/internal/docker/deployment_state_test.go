package docker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/docker/api/types"
)

func TestHealthFromStatus(t *testing.T) {
	cases := map[string]string{
		"Up 2 minutes (healthy)":          "healthy",
		"Up 5 seconds (unhealthy)":        "unhealthy",
		"Up 3 seconds (health: starting)": "starting",
		"Up 10 seconds":                   "",
		"Exited (1) 3 seconds ago":        "",
	}
	for in, want := range cases {
		if got := healthFromStatus(in); got != want {
			t.Errorf("healthFromStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRouteTargets(t *testing.T) {
	dir := t.TempDir()
	cfg := "services:\n  s:\n    loadBalancer:\n      servers:\n          - url: \"http://tako-app-web-abc12345-r0:8080\"\n"
	if err := os.WriteFile(filepath.Join(dir, "web.yml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if !routeTargets(dir, "web", "tako-app-web-abc12345-r0") {
		t.Error("route to the replica should be detected")
	}
	// A prefix of another container's name must not match.
	if routeTargets(dir, "web", "tako-app-web-abc12345") {
		t.Error("prefix of a routed container name must not count as routed")
	}
	if routeTargets(dir, "other", "tako-app-web-abc12345-r0") || routeTargets("", "web", "x") {
		t.Error("missing route file or directory must not count as routed")
	}
}

// Regression test for #243: Compose containers carry no deployment label, so the master could not
// tell how an interrupted stack ended.
func TestDeploymentStatesCoverComposeStacks(t *testing.T) {
	ct := func(name, project, oneoff, state, status string) types.Container {
		return types.Container{Names: []string{"/" + name}, State: state, Status: status, Labels: map[string]string{
			"com.docker.compose.project": project, "com.docker.compose.oneoff": oneoff,
		}}
	}
	got := deploymentStates([]types.Container{
		ct("web", "tako-app-stack", "False", "running", "Up 2 minutes (healthy)"),
		ct("migrate", "tako-app-stack", "False", "exited", "Exited (0) 2 minutes ago"),
		ct("worker", "tako-app-stack", "False", "exited", "Exited (1) 2 minutes ago"),
		ct("shell", "tako-app-stack", "True", "exited", "Exited (1) 2 minutes ago"),
		ct("unrecorded", "tako-app-other", "False", "running", "Up 2 minutes"),
		ct("foreign", "stack", "False", "running", "Up 2 minutes"),
	}, "", func(project string) string {
		return map[string]string{"tako-app-stack": "dep-1", "stack": "dep-x"}[project]
	})
	want := map[string]string{"web": "running", "migrate": "completed", "worker": "exited"}
	if len(got) != len(want) {
		t.Fatalf("states = %v", got)
	}
	for _, c := range got {
		if c.GetDeploymentId() != "dep-1" || c.GetState() != want[c.GetContainerName()] || !c.GetRouted() {
			t.Errorf("state = %v", c)
		}
	}
}
