package deploy

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestExecuteDeploy_CancelledContextPreservesExistingTraefikRoute(t *testing.T) {
	dynamicDir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynamicDir)

	// Pre-populate an existing live canonical Traefik route file
	canonicalFile := filepath.Join(dynamicDir, "my-live-svc.yml")
	originalContent := "http:\n  routers:\n    my-live-svc:\n      service: existing-live-container\n"
	if err := os.WriteFile(canonicalFile, []byte(originalContent), 0o644); err != nil {
		t.Fatalf("write canonical route failed: %v", err)
	}

	exec := NewExecutor(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel before deploy progresses

	req := &takov1.DeployRequest{
		DeploymentId: "dep-cancel-exec",
		ServiceId:    "srv-1",
		ServiceName:  "my-live-svc",
		Image:        "nginx:alpine",
		Ports:        []int32{80},
		Domains:      []string{"live.example.com"},
	}

	err := exec.ExecuteDeployWithCallback(ctx, req, nil)
	if err == nil {
		t.Fatalf("expected context cancellation error, got nil")
	}

	// Canonical Traefik config must remain untouched
	afterBytes, err := os.ReadFile(canonicalFile)
	if err != nil {
		t.Fatalf("read canonical file failed: %v", err)
	}
	if string(afterBytes) != originalContent {
		t.Fatalf("cancelled deployment must not overwrite canonical Traefik route; got %q", string(afterBytes))
	}
}
