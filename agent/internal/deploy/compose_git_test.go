package deploy

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestComposeDeployFromRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", base)
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())

	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	writeRepo := func(compose string) string {
		if err := os.MkdirAll(filepath.Join(repo, "deploy"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "deploy", "stack.yml"), []byte(compose), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, repo, "add", "-A")
		gitIn(t, repo, "commit", "-q", "-m", "update stack")
		return gitIn(t, repo, "rev-parse", "HEAD")
	}
	first := writeRepo("services:\n  web:\n    build: .\n")

	var args [][]string
	var dirs []string
	ex := &Executor{composeRunner: func(_ context.Context, dir string, a []string, _ func(string)) error {
		dirs = append(dirs, dir)
		args = append(args, append([]string(nil), a...))
		return nil
	}}
	var logs []string
	deploy := func(compose, path string) error {
		return ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "dep-git-1",
			ServiceName:  "git-stack",
			Repository:   repo,
			Branch:       "main",
			Dockerfile:   path,
			EnvVars:      map[string]string{"_TAKO_COMPOSE_FILE": compose},
		}, func(c *takov1.DeployLogChunk) { logs = append(logs, c.Step+": "+c.Message) })
	}

	if err := deploy("services:\n  web:\n    image: stored\n", "deploy/stack.yml"); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	joined := strings.Join(args[0], " ")
	if !strings.Contains(joined, "up -d --remove-orphans --build") || !strings.Contains(joined, filepath.Join("src", "deploy", "stack.yml")) {
		t.Fatalf("expected a build from the repository compose file, got %v", args[0])
	}
	if !strings.HasSuffix(dirs[0], filepath.Join("src", "deploy")) {
		t.Fatalf("compose should run next to its file, got %q", dirs[0])
	}
	if !strings.Contains(strings.Join(logs, "\n"), "Clone: HEAD commit "+first) {
		t.Fatalf("the cloned commit must be logged for the server to record it:\n%s", strings.Join(logs, "\n"))
	}

	// A second deploy updates the checkout in place.
	marker := filepath.Join(base, "tako-app-git-stack", "src", "data.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	second := writeRepo("services:\n  web:\n    build: .\n    ports: ['80']\n")
	logs = nil
	if err := deploy("services:\n  web:\n    image: stored\n", "deploy/stack.yml"); err != nil {
		t.Fatalf("redeploy: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("untracked file lost on redeploy: %v", err)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "HEAD commit "+second) {
		t.Fatalf("redeploy did not pick up the new commit:\n%s", strings.Join(logs, "\n"))
	}
	written, _ := os.ReadFile(filepath.Join(base, "tako-app-git-stack", "compose.yml"))
	if !strings.Contains(string(written), "ports") {
		t.Fatalf("lifecycle compose.yml should follow the repository file, got %q", written)
	}

	// A configured path that does not exist fails instead of falling back.
	if err := deploy("services:\n  web:\n    image: stored\n", "missing.yml"); err == nil {
		t.Fatal("expected an error for a compose path missing from the repository")
	}
	// Path traversal is refused.
	if _, err := findComposeFile(t.TempDir(), "../etc/passwd"); err == nil {
		t.Fatal("expected traversal to be refused")
	}
}

// Two stacks in one repository: without a path, the infrastructure service used to deploy the
// application's compose.yaml, which removed its database containers as orphans.
func TestComposeDeployRefusesAnotherStackFromTheSameRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", base)
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	const (
		app   = "services:\n  web:\n    build: .\n  worker:\n    build: .\n"
		infra = "services:\n  db:\n    image: postgres\n  cache:\n    image: valkey\n"
	)
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	commit := func(files map[string]string) {
		for name, content := range files {
			if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		gitIn(t, repo, "add", "-A")
		gitIn(t, repo, "commit", "-q", "-m", "change")
	}
	commit(map[string]string{"compose.yaml": app, "compose.infra.yaml": infra})

	ups := 0
	ex := &Executor{composeRunner: func(context.Context, string, []string, func(string)) error { ups++; return nil }}
	var logs string
	deploy := func(stored, path string) error {
		logs = ""
		return ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "dep-1", ServiceName: "infra", Repository: repo, Branch: "main", Dockerfile: path,
			EnvVars: map[string]string{"_TAKO_COMPOSE_FILE": stored},
		}, func(c *takov1.DeployLogChunk) { logs += c.Message + "\n" })
	}
	onDisk := func() string {
		b, _ := os.ReadFile(filepath.Join(base, "tako-app-infra", "compose.yml"))
		return string(b)
	}

	if err := deploy(infra, "compose.infra.yaml"); err != nil {
		t.Fatal(err)
	}
	err := deploy(infra+"  pooler:\n    image: pgbouncer\n", "")
	if err == nil || !strings.Contains(err.Error(), "compose.infra.yaml matches") || ups != 1 {
		t.Fatalf("err = %v after %d deploys", err, ups)
	}
	if onDisk() != infra {
		t.Fatalf("stop and start would act on another stack:\n%s", onDisk())
	}

	// Sharing one service with the wrong stack does not make it the right one.
	commit(map[string]string{"compose.yaml": app + "  cache:\n    image: valkey\n"})
	if err := deploy(infra, ""); err == nil || ups != 1 {
		t.Fatalf("err = %v after %d deploys", err, ups)
	}

	// The own stack may change, and what goes away is named.
	if err := deploy(app, ""); err != nil || !strings.Contains(logs, "no longer has db.") {
		t.Fatalf("err = %v, logs:\n%s", err, logs)
	}
	commit(map[string]string{"compose.yaml": "services:\n  web:\n    build: .\n  jobs:\n    build: .\n"})
	if err := deploy(app, ""); err != nil || !strings.Contains(logs, "no longer has cache, worker.") {
		t.Fatalf("err = %v, logs:\n%s", err, logs)
	}
}

func TestComposeDeployFromRepositoryWithoutPathAutoDetects(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())

	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	for name, content := range map[string]string{
		"Dockerfile":   "FROM alpine:3.20\n",
		"compose.yaml": "services:\n  web:\n    build: .\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "init")

	var args []string
	ex := &Executor{composeRunner: func(_ context.Context, _ string, a []string, _ func(string)) error {
		args = append([]string(nil), a...)
		return nil
	}}
	var logs []string
	err := ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
		DeploymentId: "dep-git-auto",
		ServiceName:  "auto-stack",
		Repository:   repo,
		Branch:       "main",
		EnvVars:      map[string]string{"_TAKO_COMPOSE_FILE": "services:\n  web:\n    image: stored\n"},
	}, func(c *takov1.DeployLogChunk) { logs = append(logs, c.Step+": "+c.Message) })
	if err != nil {
		t.Fatalf("deploy: %v", err)
	}
	if !strings.Contains(strings.Join(args, " "), filepath.Join("src", "compose.yaml")) {
		t.Fatalf("expected compose.yaml from the repository, got %v", args)
	}
	if strings.Contains(strings.Join(logs, "\n"), "Using Dockerfile") {
		t.Fatalf("the Dockerfile must not be used as the compose file:\n%s", strings.Join(logs, "\n"))
	}
}

// The order of Docker itself. It was the other way round, so a repository that moved to the new name and
// left the old file deployed the old one (#590).
func TestFindComposeFileFollowsTheOrderOfDocker(t *testing.T) {
	dir := t.TempDir()
	names := []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}
	for i := len(names) - 1; i >= 0; i-- {
		if err := os.WriteFile(filepath.Join(dir, names[i]), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := findComposeFile(dir, ""); err != nil || got != filepath.Join(dir, names[i]) {
			t.Errorf("with %v there: got %s, %v", names[i:], got, err)
		}
	}
}
