package traefik

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteDynamicConfig_MultipleReplicaServers(t *testing.T) {
	dir := t.TempDir()
	cfg := RouteConfig{
		ServiceName: "web",
		ConfigName:  "web",
		ContainerNames: []string{
			"tako-app-web-11223344-r0",
			"tako-app-web-11223344-r1",
			"tako-app-web-11223344-r2",
		},
		Domains:    []string{"web.example.com"},
		TargetPort: 8080,
		EnableTLS:  true,
	}

	if err := WriteDynamicConfig(dir, cfg); err != nil {
		t.Fatalf("WriteDynamicConfig failed: %v", err)
	}

	contentBytes, err := os.ReadFile(filepath.Join(dir, "web.yml"))
	if err != nil {
		t.Fatalf("ReadFile web.yml failed: %v", err)
	}
	content := string(contentBytes)

	for _, host := range cfg.ContainerNames {
		wantURL := `url: "http://` + host + `:8080"`
		if !strings.Contains(content, wantURL) {
			t.Errorf("expected loadBalancer.servers to contain %s, got:\n%s", wantURL, content)
		}
	}
}
