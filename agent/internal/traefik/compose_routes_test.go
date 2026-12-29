package traefik

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestComposeRouteDomainsUsesOwnedFilesAndKeepsPausedTargets(t *testing.T) {
	for _, maintenance := range []bool{false, true} {
		dir := t.TempDir()
		routes := []ComposeRoute{
			{TargetService: "web", TargetPort: 80, Domains: []string{"web.example.com"}, EnableTLS: true},
			{TargetService: "api", TargetPort: 8080, Domains: []string{"api.example.com"}},
		}
		err := WriteComposeRoutes(dir, "stack", "tako-app-stack", routes, maintenance, nil, RateLimit{}, func(name string) []string {
			return []string{"stack-" + name + "-1"}
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteDynamicConfig(dir, RouteConfig{
			ServiceName: "stack-alternate", Domains: []string{"another.example.com"},
			ContainerName: "stack-web-1", TargetPort: 80,
		}); err != nil {
			t.Fatal(err)
		}
		got := ComposeRouteDomains(dir, "stack")
		if !slices.Equal(got["stack-web-1"], []string{"web.example.com"}) ||
			!slices.Equal(got["stack-api-1"], []string{"api.example.com"}) {
			t.Errorf("maintenance=%v: domain-to-container observation = %v", maintenance, got)
		}
	}
}

func TestWriteComposeRoutes_TwoDomainsTwoContainers(t *testing.T) {
	dir := t.TempDir()
	hosts := map[string][]string{"app": {"tako-app-stack-app-1"}, "worker": {"tako-app-stack-worker-1"}}
	routes := []ComposeRoute{
		{TargetService: "app", TargetPort: 3000, Domains: []string{"siakad.example.com"}, EnableTLS: true},
		{TargetService: "worker", TargetPort: 4000, Domains: []string{"spmb.example.com"}, EnableTLS: true},
	}
	if err := WriteComposeRoutes(dir, "stack", "tako-app-stack", routes, false, nil, RateLimit{}, func(s string) []string { return hosts[s] }); err != nil {
		t.Fatal(err)
	}
	app := readFile(t, filepath.Join(dir, "stack-app-3000.yml"))
	worker := readFile(t, filepath.Join(dir, "stack-worker-4000.yml"))
	if !strings.Contains(app, "http://tako-app-stack-app-1:3000") || !strings.Contains(app, "siakad.example.com") || strings.Contains(app, "spmb") {
		t.Fatalf("app config wrong:\n%s", app)
	}
	if !strings.Contains(worker, "http://tako-app-stack-worker-1:4000") || !strings.Contains(worker, "spmb.example.com") {
		t.Fatalf("worker config wrong:\n%s", worker)
	}

	// Removing a domain rewrites routes and drops the stale file.
	if err := WriteComposeRoutes(dir, "stack", "tako-app-stack", routes[:1], false, nil, RateLimit{}, func(s string) []string { return hosts[s] }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "stack-worker-4000.yml")); !os.IsNotExist(err) {
		t.Fatalf("stale worker route must be removed, err=%v", err)
	}
}

func TestWriteComposeRoutes_MissingTargetErrorsWithoutTouchingConfig(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "stack.yml")
	_ = os.WriteFile(existing, []byte("keep"), 0o644)
	routes := []ComposeRoute{{TargetService: "ghost", TargetPort: 80, Domains: []string{"a.example.com"}}}
	err := WriteComposeRoutes(dir, "stack", "tako-app-stack", routes, false, nil, RateLimit{}, func(string) []string { return nil })
	if err == nil || !strings.Contains(err.Error(), `"ghost"`) {
		t.Fatalf("want explicit error, got %v", err)
	}
	if readFile(t, existing) != "keep" {
		t.Fatal("existing routing must stay intact when a target cannot be resolved")
	}
}

func TestWriteComposeRoutes_LegacyRouteKeepsServiceFileName(t *testing.T) {
	dir := t.TempDir()
	routes := []ComposeRoute{{TargetPort: 80, Domains: []string{"old.example.com"}, EnableTLS: true}}
	if err := WriteComposeRoutes(dir, "stack", "tako-app-stack", routes, false, nil, RateLimit{}, func(string) []string { return []string{"tako-app-stack-app-1"} }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "stack.yml")), "http://tako-app-stack-app-1:80") {
		t.Fatal("legacy route should keep stack.yml and the resolved host")
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
