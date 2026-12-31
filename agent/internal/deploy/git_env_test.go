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

// The fake ssh runs on this machine what git asks of the server, and keeps what it was called with.
func TestAPrivateRepositoryIsReadWithItsKey(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	bin, tmp, state := t.TempDir(), t.TempDir(), t.TempDir()
	const ssh = `#!/bin/sh
echo "$*" >>"$FAKE_SSH/calls"
while [ $# -gt 0 ]; do case $1 in -i) cp "$2" "$FAKE_SSH/key"; stat -c %a "$2" >"$FAKE_SSH/mode"; esac; last=$1; shift; done
exec sh -c "$last"
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(ssh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_SSH", bin)
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TAKO_STATE_FILE", filepath.Join(state, "agent.json"))
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())

	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "compose.yaml"), []byte("services:\n  web:\n    image: web\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "first")

	ex := &Executor{composeRunner: func(_ context.Context, dir string, _ []string, _ func(string)) error { return nil }}
	var logs strings.Builder
	deploy := func(key string) error {
		return ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "d", ServiceName: "private", Repository: "git@git.example.com:" + repo, Branch: "main",
			EnvVars: map[string]string{"_TAKO_COMPOSE_FROM_GIT": "1", "_TAKO_DEPLOY_KEY": key},
		}, func(c *takov1.DeployLogChunk) { logs.WriteString(c.Message + "\n") })
	}
	for _, key := range []string{"first key\n", "second key\n"} { // a clone, then an update of it
		if err := deploy(key); err != nil {
			t.Fatalf("%v\n%s", err, logs.String())
		}
		got, _ := os.ReadFile(filepath.Join(bin, "key"))
		mode, _ := os.ReadFile(filepath.Join(bin, "mode"))
		if string(got) != key || strings.TrimSpace(string(mode)) != "600" {
			t.Errorf("ssh had the key %q with mode %s", got, mode)
		}
	}
	calls, _ := os.ReadFile(filepath.Join(bin, "calls"))
	for _, want := range []string{"IdentitiesOnly=yes", "BatchMode=yes", "StrictHostKeyChecking=accept-new", "UserKnownHostsFile=" + filepath.Join(state, "known_hosts"), "git@git.example.com"} {
		if !strings.Contains(string(calls), want) {
			t.Errorf("ssh without %s: %s", want, calls)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "tako-key-*")); len(left) != 0 {
		t.Errorf("the key stayed on the disk: %v", left)
	}
	if strings.Contains(logs.String(), "second key") {
		t.Error("the log shows the key")
	}
}
