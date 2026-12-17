package deploy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestExecutorComposeDeployAndLifecycleActions(t *testing.T) {
	composeBaseDir := t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", composeBaseDir)
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())

	type recordedCall struct {
		dir  string
		args []string
	}
	var calls []recordedCall

	fakeRunner := func(_ context.Context, dir string, args []string, onLine func(string)) error {
		cp := make([]string, len(args))
		copy(cp, args)
		calls = append(calls, recordedCall{dir: dir, args: cp})
		if onLine != nil {
			onLine("Container tako-app-my-stack-web-1 Started")
		}
		return nil
	}

	exec := &Executor{
		composeRunner: fakeRunner,
	}

	composeYAML := "services:\n  web:\n    image: nginx:alpine\n"
	var chunks []*takov1.DeployLogChunk

	req := &takov1.DeployRequest{
		DeploymentId: "dep-cmp-1",
		ServiceId:    "srv-cmp-1",
		ServiceName:  "my-stack",
		Ports:        []int32{80},
		EnvVars: map[string]string{
			"_TAKO_COMPOSE_FILE": composeYAML,
			"_TAKO_SERVICE_TYPE": "app",
			"APP_SECRET":         "s3cr3t",
			"APP_ENV":            "production",
		},
	}

	if err := exec.ExecuteDeployWithCallback(context.Background(), req, func(c *takov1.DeployLogChunk) {
		chunks = append(chunks, c)
	}); err != nil {
		t.Fatalf("ExecuteDeployWithCallback compose failed: %v", err)
	}

	if len(calls) != 1 {
		t.Fatalf("expected 1 docker compose invocation, got %d", len(calls))
	}
	joinedArgs := strings.Join(calls[0].args, " ")
	if !strings.Contains(joinedArgs, "-p tako-app-my-stack") ||
		!strings.Contains(joinedArgs, "up -d --remove-orphans") {
		t.Fatalf("unexpected compose up args: %v", calls[0].args)
	}

	// Verify compose.yml and .env (0600 permissions, no _TAKO_ leakage)
	projectDir := filepath.Join(composeBaseDir, "tako-app-my-stack")
	writtenCompose, err := os.ReadFile(filepath.Join(projectDir, "compose.yml"))
	if err != nil || string(writtenCompose) != composeYAML {
		t.Fatalf("compose.yml mismatch: err=%v content=%q", err, string(writtenCompose))
	}
	envPath := filepath.Join(projectDir, ".env")
	fi, err := os.Stat(envPath)
	if err != nil {
		t.Fatalf("expected .env file at %s: %v", envPath, err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("expected .env mode 0600, got %o", fi.Mode().Perm())
	}
	envContent, _ := os.ReadFile(envPath)
	if !strings.Contains(string(envContent), "APP_SECRET=s3cr3t") || strings.Contains(string(envContent), "_TAKO_COMPOSE_FILE") {
		t.Errorf("unexpected .env content:\n%s", string(envContent))
	}

	// Verify streamed output and Live step were emitted
	sawLive := false
	sawStreamed := false
	for _, c := range chunks {
		if c.Step == "Live" {
			sawLive = true
		}
		if strings.Contains(c.Message, "tako-app-my-stack-web-1 Started") {
			sawStreamed = true
		}
	}
	if !sawLive || !sawStreamed {
		t.Fatalf("expected streamed compose output and Live step; sawStreamed=%v sawLive=%v", sawStreamed, sawLive)
	}

	// Verify lifecycle actions: stop, restart, remove
	for _, action := range []struct {
		name     string
		wantArgs string
	}{
		{"stop", "stop"},
		{"restart", "restart"},
		{"remove", "down --remove-orphans"},
	} {
		handled, err := ExecuteComposeActionWithRunner(context.Background(), "tako-app-my-stack", action.name, fakeRunner)
		if err != nil || !handled {
			t.Fatalf("ExecuteComposeAction(%s) failed: handled=%v err=%v", action.name, handled, err)
		}
		last := strings.Join(calls[len(calls)-1].args, " ")
		if !strings.Contains(last, "-p tako-app-my-stack") || !strings.Contains(last, action.wantArgs) {
			t.Errorf("action %s produced args %q, expected %q", action.name, last, action.wantArgs)
		}
	}

	// After remove, project directory should be cleaned up and subsequent actions return handled=false
	if _, err := os.Stat(projectDir); !os.IsNotExist(err) {
		t.Errorf("expected compose project dir %s to be removed after remove action", projectDir)
	}
	handled, err := ExecuteComposeActionWithRunner(context.Background(), "tako-app-my-stack", "stop", fakeRunner)
	if err != nil || handled {
		t.Errorf("expected handled=false after remove, got handled=%v err=%v", handled, err)
	}
}
