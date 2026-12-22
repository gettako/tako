package deploy_test

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"gettako.dev/tako/agent/internal/deploy"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc"
)

type mockDeployStream struct {
	grpc.ServerStream
	mu     sync.Mutex
	chunks []*takov1.DeployLogChunk
}

func (m *mockDeployStream) Send(chunk *takov1.DeployLogChunk) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.chunks = append(m.chunks, chunk)
	return nil
}

func (m *mockDeployStream) Context() context.Context {
	return context.Background()
}

func TestExecuteDeploy(t *testing.T) {
	executor := deploy.NewExecutor(nil) // nil docker client for simulated run

	stream := &mockDeployStream{}
	req := &takov1.DeployRequest{
		DeploymentId: "dep-test-1",
		ServiceId:    "srv-test-1",
		ServiceName:  "web-service",
		Image:        "sample-app:latest",
		Ports:        []int32{3000},
		Domains:      []string{"app.example.com"},
	}

	err := executor.ExecuteDeploy(context.Background(), req, stream)
	if err != nil {
		t.Fatalf("ExecuteDeploy failed: %v", err)
	}

	stream.mu.Lock()
	chunks := stream.chunks
	stream.mu.Unlock()

	if len(chunks) < 4 {
		t.Fatalf("expected at least 4 log chunks, got %d", len(chunks))
	}

	lastChunk := chunks[len(chunks)-1]
	if lastChunk.GetStep() != "Live" {
		t.Errorf("expected final step Live, got %s", lastChunk.GetStep())
	}
}

func TestExecuteDeploy_LocalGitRepo(t *testing.T) {
	// Create a local git repo with a Dockerfile
	repoDir, err := os.MkdirTemp("", "local-git-repo-*")
	if err != nil {
		t.Fatalf("failed to create temp repo dir: %v", err)
	}
	defer os.RemoveAll(repoDir)

	_ = exec.Command("git", "init", repoDir).Run()
	_ = exec.Command("git", "-C", repoDir, "config", "user.email", "test@example.com").Run()
	_ = exec.Command("git", "-C", repoDir, "config", "user.name", "Test").Run()

	dockerfilePath := filepath.Join(repoDir, "Dockerfile")
	_ = os.WriteFile(dockerfilePath, []byte("FROM alpine:3.19\nCMD [\"echo\", \"hello world\"]\n"), 0o644)

	_ = exec.Command("git", "-C", repoDir, "add", ".").Run()
	_ = exec.Command("git", "-C", repoDir, "commit", "-m", "init").Run()

	executor := deploy.NewExecutor(nil)
	stream := &mockDeployStream{}
	req := &takov1.DeployRequest{
		DeploymentId: "dep-test-local",
		ServiceId:    "srv-test-local",
		ServiceName:  "local-app",
		Repository:   repoDir,
		Dockerfile:   "Dockerfile",
		Image:        "local-app:latest",
	}

	err = executor.ExecuteDeploy(context.Background(), req, stream)
	if err != nil {
		t.Fatalf("ExecuteDeploy with local git repo failed: %v", err)
	}

	stream.mu.Lock()
	chunks := stream.chunks
	stream.mu.Unlock()

	foundCloneSuccess := false
	for _, c := range chunks {
		if c.GetStep() == "Clone" && (c.GetMessage() == "Successfully cloned "+repoDir) {
			foundCloneSuccess = true
			break
		}
	}

	if !foundCloneSuccess {
		t.Errorf("expected successful clone log message for local repo")
	}
}

func TestExecuteDeploy_PublishToHost(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	executor := deploy.NewExecutor(nil) // nil docker client for simulated run

	stream := &mockDeployStream{}
	req := &takov1.DeployRequest{
		DeploymentId:  "dep-test-host",
		ServiceId:     "srv-test-host",
		ServiceName:   "host-service",
		CommitHash:    "f3e9a3a1",
		Ports:         []int32{1337},
		PublishToHost: true,
		Domains:       []string{"host-service.sslip.io"},
	}

	err := executor.ExecuteDeploy(context.Background(), req, stream)
	if err != nil {
		t.Fatalf("ExecuteDeploy failed: %v", err)
	}

	stream.mu.Lock()
	chunks := stream.chunks
	stream.mu.Unlock()

	lastChunk := chunks[len(chunks)-1]
	if lastChunk.GetStep() != "Live" {
		t.Errorf("expected final step Live, got %s", lastChunk.GetStep())
	}
}

func TestExecuteDeploy_InvalidGitRepoFails(t *testing.T) {
	executor := deploy.NewExecutor(nil)
	stream := &mockDeployStream{}
	req := &takov1.DeployRequest{
		DeploymentId: "dep-test-invalid-git",
		ServiceId:    "srv-test-invalid-git",
		ServiceName:  "invalid-app",
		Repository:   "https://non-existent.invalid/org/fake-repo.git",
		Dockerfile:   "Dockerfile",
		Image:        "fake-app:latest",
	}

	err := executor.ExecuteDeploy(context.Background(), req, stream)
	if err == nil {
		t.Fatalf("expected deployment to fail for non-existent git repository, got nil")
	}
}

func TestExecuteDeploy_WithPrivateRegistryAuth(t *testing.T) {
	executor := deploy.NewExecutor(nil)
	stream := &mockDeployStream{}

	authJSON := `{"username":"octocat","password":"secretpassword","serveraddress":"ghcr.io"}`
	encodedAuth := base64.StdEncoding.EncodeToString([]byte(authJSON))

	req := &takov1.DeployRequest{
		DeploymentId: "dep-test-reg",
		ServiceId:    "srv-test-reg",
		ServiceName:  "private-app",
		Image:        "ghcr.io/octocat/private-app:v1.0.0",
		EnvVars: map[string]string{
			"_TAKO_REGISTRY_AUTH": encodedAuth,
			"APP_ENV":             "production",
		},
		Ports:   []int32{8080},
		Domains: []string{"private.example.com"},
	}

	err := executor.ExecuteDeploy(context.Background(), req, stream)
	if err != nil {
		t.Fatalf("ExecuteDeploy with private registry auth failed: %v", err)
	}

	stream.mu.Lock()
	chunks := stream.chunks
	stream.mu.Unlock()

	foundPushLoad := false
	for _, c := range chunks {
		if c.GetStep() == "Push/Load image" {
			foundPushLoad = true
			break
		}
	}
	if !foundPushLoad {
		t.Errorf("expected Push/Load image step in deployment logs")
	}
}
