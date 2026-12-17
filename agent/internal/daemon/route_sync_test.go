package daemon_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/agent/internal/daemon"
)

func TestApplyRouteSyncAction_WritesAndUpdatesTraefikConfig(t *testing.T) {
	dynDir := t.TempDir()

	payload1, _ := json.Marshal(map[string]any{
		"serviceName": "web-api",
		"domains":     []string{"api.example.com", "web-api-127-0-0-1.sslip.io"},
		"targetPort":  8080,
		"enableTls":   true,
	})
	if err := daemon.ApplyRouteSyncAction(context.Background(), nil, dynDir, "tako-app-web-api", daemon.SyncRoutesActionPrefix+string(payload1)); err != nil {
		t.Fatalf("ApplyRouteSyncAction failed: %v", err)
	}

	cfgPath := filepath.Join(dynDir, "web-api.yml")
	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("expected Traefik config %s to exist: %v", cfgPath, err)
	}
	yamlStr := string(content)
	if !strings.Contains(yamlStr, "api.example.com") || !strings.Contains(yamlStr, "http://tako-app-web-api:8080") {
		t.Fatalf("unexpected Traefik YAML:\n%s", yamlStr)
	}

	// Remove custom domain -> config updated without api.example.com
	payload2, _ := json.Marshal(map[string]any{
		"serviceName": "web-api",
		"domains":     []string{"web-api-127-0-0-1.sslip.io"},
		"targetPort":  8080,
		"enableTls":   false,
	})
	if err := daemon.ApplyRouteSyncAction(context.Background(), nil, dynDir, "tako-app-web-api", daemon.SyncRoutesActionPrefix+string(payload2)); err != nil {
		t.Fatalf("ApplyRouteSyncAction update failed: %v", err)
	}
	content2, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("expected Traefik config to still exist: %v", err)
	}
	if strings.Contains(string(content2), "api.example.com") {
		t.Fatalf("removed domain still present in Traefik YAML:\n%s", string(content2))
	}
}
