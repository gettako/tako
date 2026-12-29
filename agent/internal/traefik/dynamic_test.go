package traefik_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/agent/internal/traefik"
)

func TestWriteAndRemoveDynamicConfig(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "traefik-dynamic-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	cfg := traefik.RouteConfig{
		ServiceName: "my-service",
		Domains:     []string{"app.example.com"},
		TargetPort:  8080,
		EnableTLS:   true,
	}

	if err := traefik.WriteDynamicConfig(tempDir, cfg); err != nil {
		t.Fatalf("failed to write dynamic config: %v", err)
	}

	expectedFile := filepath.Join(tempDir, "my-service.yml")
	content, err := os.ReadFile(expectedFile)
	if err != nil {
		t.Fatalf("expected file to exist: %v", err)
	}

	if len(content) == 0 {
		t.Fatalf("dynamic config file is empty")
	}

	if err := traefik.RemoveDynamicConfig(tempDir, "my-service"); err != nil {
		t.Fatalf("failed to remove dynamic config: %v", err)
	}

	if _, err := os.Stat(expectedFile); !os.IsNotExist(err) {
		t.Fatalf("expected file to be deleted")
	}
}

func TestWriteDynamicConfig_MixedDomains(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "traefik-mixed-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	cfg := traefik.RouteConfig{
		ServiceName: "tako-demo-hello",
		Domains: []string{
			"demo.gettako.dev",
			"tako-demo-hello-43-156-243-241.sslip.io",
			"9af03555-43-156-243-241.sslip.io",
		},
		TargetPort: 1337,
		EnableTLS:  true,
	}

	if err := traefik.WriteDynamicConfig(tempDir, cfg); err != nil {
		t.Fatalf("failed to write dynamic config: %v", err)
	}

	file := filepath.Join(tempDir, "tako-demo-hello.yml")
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("failed to read file: %v", err)
	}

	s := string(content)
	// Preview router must appear BEFORE root middlewares: section
	previewIdx := strings.Index(s, "tako-demo-hello-preview:")
	midIdx := strings.Index(s, "\n  middlewares:\n")

	if previewIdx == -1 {
		t.Fatalf("expected tako-demo-hello-preview in config")
	}
	if midIdx == -1 {
		t.Fatalf("expected middlewares in config")
	}
	if previewIdx > midIdx {
		t.Fatalf("tako-demo-hello-preview (%d) must appear BEFORE middlewares (%d)\nContent:\n%s", previewIdx, midIdx, s)
	}
}

func TestWriteDynamicConfig_MaintenanceModeStopsTrafficWith503(t *testing.T) {
	tempDir := t.TempDir()

	// In maintenance the page of the agent answers, with 503.
	cfgMaint := traefik.RouteConfig{
		ServiceName:     "maint-svc",
		ContainerName:   "tako-app-maint-svc-12345678",
		Domains:         []string{"maint.example.com"},
		TargetPort:      8080,
		EnableTLS:       false,
		MaintenanceMode: true,
	}
	if err := traefik.WriteDynamicConfig(tempDir, cfgMaint); err != nil {
		t.Fatalf("WriteDynamicConfig(maintenance=true) failed: %v", err)
	}
	rawMaint, err := os.ReadFile(filepath.Join(tempDir, "maint-svc.yml"))
	if err != nil {
		t.Fatalf("failed to read maint-svc.yml: %v", err)
	}
	sMaint := string(rawMaint)
	if !strings.Contains(sMaint, "- url: 'http://tako-agent:8088'") || !strings.Contains(sMaint, "X-Tako-Placeholder: maintenance") {
		t.Fatalf("expected the maintenance page, got:\n%s", sMaint)
	}
	if strings.Contains(sMaint, "http://tako-app-maint-svc-12345678:8080") {
		t.Fatalf("maintenance mode must NOT forward traffic to container backend:\n%s", sMaint)
	}

	// Disable maintenance mode -> restores container backend URL
	cfgMaint.MaintenanceMode = false
	if err := traefik.WriteDynamicConfig(tempDir, cfgMaint); err != nil {
		t.Fatalf("WriteDynamicConfig(maintenance=false) failed: %v", err)
	}
	rawNormal, err := os.ReadFile(filepath.Join(tempDir, "maint-svc.yml"))
	if err != nil {
		t.Fatalf("failed to read maint-svc.yml after restore: %v", err)
	}
	sNormal := string(rawNormal)
	if strings.Contains(sNormal, "tako-agent") || strings.Contains(sNormal, "maintenance") {
		t.Fatalf("the maintenance page is still there:\n%s", sNormal)
	}
	if !strings.Contains(sNormal, "http://tako-app-maint-svc-12345678:8080") {
		t.Fatalf("expected restored backend URL in Traefik config, got:\n%s", sNormal)
	}
}

func TestWriteDynamicConfig_PathRoutes(t *testing.T) {
	dir := t.TempDir()
	err := traefik.WriteDynamicConfig(dir, traefik.RouteConfig{
		ServiceName: "svc",
		ConfigName:  "svc",
		Domains:     []string{"app-1-2-3-4.sslip.io"},
		PathRoutes: []traefik.PathRoute{
			{Domain: "app-1-2-3-4.sslip.io", Path: "/api/", InternalPath: "/"},
			{Domain: "app-1-2-3-4.sslip.io", Path: "/v2", InternalPath: "/v1"},
			{Domain: "app-1-2-3-4.sslip.io", Path: "/same", InternalPath: "/same"},
		},
		TargetPort: 8080,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "svc.yml"))
	out := string(raw)
	for _, want := range []string{
		"Host(`app-1-2-3-4.sslip.io`) && PathPrefix(`/api`)",
		"stripPrefix:",
		`- "/api"`,
		"replacePathRegex:",
		`replacement: "/v1$1"`,
		"svc-path2:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("config missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "svc-path2-mw") || strings.Count(out, "stripPrefix:") != 1 {
		t.Errorf("same path must not get a rewrite middleware:\n%s", out)
	}
}

func TestWriteDynamicConfig_PathRoutesOnlyHost(t *testing.T) {
	dir := t.TempDir()
	err := traefik.WriteDynamicConfig(dir, traefik.RouteConfig{
		ServiceName: "svc",
		EnableTLS:   true,
		PathRoutes:  []traefik.PathRoute{{Domain: "example.com", Path: "/api", InternalPath: "/", EnableTLS: true}},
		TargetPort:  8080,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "svc.yml"))
	out := string(raw)
	for _, want := range []string{"svc-path0-secure:", "svc-path0-web:", "svc-redirect-ssl:", "websecure"} {
		if !strings.Contains(out, want) {
			t.Errorf("config missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Host(`example.com`)\"") {
		t.Errorf("path-only domain must not get a host catch-all:\n%s", out)
	}
}

func TestSyncServerHosts_DropsAndRestoresDeadReplica(t *testing.T) {
	dir := t.TempDir()
	hosts := []string{"tako-app-svc-r0", "tako-app-svc-r1", "tako-app-svc-r2"}
	if err := traefik.WriteDynamicConfig(dir, traefik.RouteConfig{
		ServiceName: "svc", Domains: []string{"a.sslip.io"}, TargetPort: 8080,
		ContainerName: hosts[0], ContainerNames: hosts,
	}); err != nil {
		t.Fatal(err)
	}
	read := func() string { b, _ := os.ReadFile(filepath.Join(dir, "svc.yml")); return string(b) }

	wrote, err := traefik.SyncServerHosts(dir, "svc", hosts, func(h string) bool { return h != "tako-app-svc-r1" })
	if err != nil || !wrote {
		t.Fatalf("expected a write, got wrote=%v err=%v", wrote, err)
	}
	if out := read(); strings.Contains(out, "svc-r1:8080") || !strings.Contains(out, "svc-r0:8080") || !strings.Contains(out, "svc-r2:8080") {
		t.Fatalf("dead replica should be dropped:\n%s", out)
	}

	if wrote, _ = traefik.SyncServerHosts(dir, "svc", hosts, func(string) bool { return true }); !wrote {
		t.Fatal("restarted replica should be added back")
	}
	if !strings.Contains(read(), "svc-r1:8080") {
		t.Fatalf("replica not restored:\n%s", read())
	}

	// A different deployment's replicas, or every replica down, must not touch the file.
	if wrote, _ = traefik.SyncServerHosts(dir, "svc", []string{"other-r0"}, func(string) bool { return false }); wrote {
		t.Fatal("unrelated deployment must not rewrite the config")
	}
	before := read()
	if wrote, _ = traefik.SyncServerHosts(dir, "svc", hosts, func(string) bool { return false }); wrote || read() != before {
		t.Fatal("all replicas down must leave the config unchanged")
	}
}

func TestWriteDynamicConfig_PreviewRanksBelowCanonical(t *testing.T) {
	dir := t.TempDir()
	host := "svc-1-2-3-4.sslip.io"
	if err := traefik.WriteDynamicConfig(dir, traefik.RouteConfig{
		ServiceName: "svc", ConfigName: "svc-aaaa1111", Domains: []string{host}, TargetPort: 80,
		Priority: traefik.PreviewPriority,
	}); err != nil {
		t.Fatal(err)
	}
	if err := traefik.WriteDynamicConfig(dir, traefik.RouteConfig{
		ServiceName: "svc", ConfigName: "svc", Domains: []string{host}, TargetPort: 80,
	}); err != nil {
		t.Fatal(err)
	}
	preview, _ := os.ReadFile(filepath.Join(dir, "svc-aaaa1111.yml"))
	canonical, _ := os.ReadFile(filepath.Join(dir, "svc.yml"))
	if !strings.Contains(string(preview), "priority: 99") {
		t.Errorf("preview route must rank below the canonical one:\n%s", preview)
	}
	if !strings.Contains(string(canonical), "priority: 100") {
		t.Errorf("canonical route needs an explicit priority:\n%s", canonical)
	}
}
