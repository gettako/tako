package docker

import (
	"os"
	"path/filepath"
	"testing"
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
