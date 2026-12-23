package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/network"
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

func TestResolveComposeCommand_PluginFallbackAndMissingError(t *testing.T) {
	ctx := context.Background()

	t.Run("prefers docker compose plugin when available", func(t *testing.T) {
		lookPath := func(name string) (string, error) {
			if name == "docker" {
				return "/usr/bin/docker", nil
			}
			return "", os.ErrNotExist
		}
		probe := func(_ context.Context, bin string, args ...string) error {
			if bin == "/usr/bin/docker" && len(args) == 2 && args[0] == "compose" && args[1] == "version" {
				return nil
			}
			return os.ErrInvalid
		}

		bin, prefix, err := resolveComposeCommand(ctx, lookPath, probe)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if bin != "/usr/bin/docker" || len(prefix) != 1 || prefix[0] != "compose" {
			t.Fatalf("expected (/usr/bin/docker, [compose]), got (%q, %v)", bin, prefix)
		}
	})

	t.Run("falls back to standalone docker-compose when docker compose plugin is missing", func(t *testing.T) {
		lookPath := func(name string) (string, error) {
			switch name {
			case "docker":
				return "/usr/bin/docker", nil
			case "docker-compose":
				return "/usr/local/bin/docker-compose", nil
			default:
				return "", os.ErrNotExist
			}
		}
		probe := func(_ context.Context, _ string, _ ...string) error {
			return os.ErrInvalid // simulates docker without compose plugin
		}

		bin, prefix, err := resolveComposeCommand(ctx, lookPath, probe)
		if err != nil {
			t.Fatalf("expected fallback to succeed, got %v", err)
		}
		if bin != "/usr/local/bin/docker-compose" || len(prefix) != 0 {
			t.Fatalf("expected (/usr/local/bin/docker-compose, []), got (%q, %v)", bin, prefix)
		}
	})

	t.Run("returns actionable error when neither plugin nor standalone binary exists", func(t *testing.T) {
		lookPath := func(name string) (string, error) {
			if name == "docker" {
				return "/usr/bin/docker", nil
			}
			return "", os.ErrNotExist
		}
		probe := func(_ context.Context, _ string, _ ...string) error {
			return os.ErrInvalid
		}

		_, _, err := resolveComposeCommand(ctx, lookPath, probe)
		if err == nil {
			t.Fatalf("expected actionable error when compose plugin is unavailable")
		}
		msg := err.Error()
		if !strings.Contains(msg, "docker-cli-compose") || !strings.Contains(msg, "docker-compose") {
			t.Fatalf("expected error to mention docker-cli-compose and docker-compose, got: %s", msg)
		}
	})
}

func TestAgentDockerfileIncludesDockerCompose(t *testing.T) {
	dockerfilePath := filepath.Clean(filepath.Join("..", "..", "Dockerfile"))
	raw, err := os.ReadFile(dockerfilePath)
	if err != nil {
		t.Fatalf("failed to read agent/Dockerfile at %s: %v", dockerfilePath, err)
	}
	content := string(raw)
	_, runner, _ := strings.Cut(content, " AS runner")
	if !strings.Contains(runner, "/usr/local/bin/docker-compose") {
		t.Fatalf("expected the runner stage of agent/Dockerfile to have docker-compose, got:\n%s", content)
	}
}

func TestExecutorComposeDeployRoutesDomainsToTargetServices(t *testing.T) {
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	dynDir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynDir)

	lbl := func(svc string) map[string]string {
		return map[string]string{"com.docker.compose.project": "tako-app-stack", "com.docker.compose.service": svc}
	}
	eng := &fakeDockerEngine{containers: []types.Container{
		{Names: []string{"/tako-app-stack-app-1"}, Labels: lbl("app")},
		{Names: []string{"/tako-app-stack-pgbouncer-1"}, Labels: lbl("pgbouncer")},
	}}
	exec := &Executor{
		dockerCli:     eng,
		probeInterval: time.Millisecond,
		composeRunner: func(context.Context, string, []string, func(string)) error { return nil },
	}
	req := func(routes string) *takov1.DeployRequest {
		return &takov1.DeployRequest{
			DeploymentId: "dep-r", ServiceId: "srv-r", ServiceName: "stack", Domains: []string{"a.example.com"},
			EnvVars: map[string]string{"_TAKO_COMPOSE_FILE": "services:\n  app:\n    image: x\n", "_TAKO_DOMAIN_ROUTES": routes},
		}
	}

	good := `[{"targetService":"app","targetPort":3000,"domains":["siakad.example.com"],"enableTls":true}]`
	if err := exec.ExecuteDeployWithCallback(context.Background(), req(good), nil); err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile(filepath.Join(dynDir, "stack-app-3000.yml"))
	if err != nil || !strings.Contains(string(cfg), "http://tako-app-stack-app-1:3000") {
		t.Fatalf("route must point at the app container, not pgbouncer: err=%v\n%s", err, cfg)
	}

	bad := `[{"targetService":"ghost","targetPort":3000,"domains":["x.example.com"]}]`
	if err := exec.ExecuteDeployWithCallback(context.Background(), req(bad), nil); err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("missing target must fail the deploy explicitly, got %v", err)
	}
}

func TestExecutorComposeDeployAttachesRouteTargetsToTakoNetwork(t *testing.T) {
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())

	lbl := func(svc string) map[string]string {
		return map[string]string{"com.docker.compose.project": "tako-app-stack", "com.docker.compose.service": svc}
	}
	onTako := types.SummaryNetworkSettings{Networks: map[string]*network.EndpointSettings{"tako-network": {}}}
	eng := &fakeDockerEngine{containers: []types.Container{
		// Only on its own compose networks: Traefik cannot reach it.
		{Names: []string{"/tako-app-stack-app-1"}, Labels: lbl("app"),
			NetworkSettings: &types.SummaryNetworkSettings{Networks: map[string]*network.EndpointSettings{"stack_internal": {}}}},
		// Already attached: must not be reconnected.
		{Names: []string{"/tako-app-stack-web-1"}, Labels: lbl("web"), NetworkSettings: &onTako},
		// Not a route target: left alone.
		{Names: []string{"/tako-app-stack-db-1"}, Labels: lbl("db")},
	}}
	exec := &Executor{
		dockerCli:     eng,
		probeInterval: time.Millisecond,
		composeRunner: func(context.Context, string, []string, func(string)) error { return nil },
	}
	routes := `[{"targetService":"app","targetPort":3000,"domains":["a.example.com"]},` +
		`{"targetService":"web","targetPort":80,"domains":["b.example.com"]}]`
	req := &takov1.DeployRequest{
		DeploymentId: "dep-n", ServiceId: "srv-n", ServiceName: "stack",
		EnvVars: map[string]string{"_TAKO_COMPOSE_FILE": "services:\n  app:\n    image: x\n", "_TAKO_DOMAIN_ROUTES": routes},
	}
	if err := exec.ExecuteDeployWithCallback(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"tako-network<-tako-app-stack-app-1"}
	if strings.Join(eng.networkConnects, ",") != strings.Join(want, ",") {
		t.Fatalf("network connects = %v, want %v", eng.networkConnects, want)
	}

	// A failed attach must fail the deploy instead of leaving a 502 behind.
	eng.networkConnects = nil
	eng.networkConnectErr = errors.New("boom")
	if err := exec.ExecuteDeployWithCallback(context.Background(), req, nil); err == nil || !strings.Contains(err.Error(), "tako-network") {
		t.Fatalf("expected an attach failure, got %v", err)
	}
}
