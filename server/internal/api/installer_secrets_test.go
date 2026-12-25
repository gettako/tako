package api

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const awkwardPassword = ` a$(touch pwned)` + "`touch pwned`" + `"q" 's' #h $HOME ${HOME} $$ \n \\ : {x} end\`

// installerLib runs a script with the functions of the installer, without a terminal, in dir.
func runInstallerLib(t *testing.T, dir, script string, env ...string) string {
	t.Helper()
	cmd := exec.Command("setsid", "-w", "bash", "-euo", "pipefail", "-c", `TAKO_INSTALLER_LIB_ONLY=1 source "$INSTALLER"; `+script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append(env, "INSTALLER="+filepath.Join(repoRootFromServerAPI(t), "install.sh"))...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(out)
}

// #439: the prompt ran what was typed into it, as root.
func TestThePromptsOfTheInstallerRunNothing(t *testing.T) {
	dir := t.TempDir()
	for _, prompt := range []string{"prompt_secret", "prompt_input"} {
		if got := runInstallerLib(t, dir, prompt+` ask "$P" ANSWER; printf '%s' "$ANSWER"`, "P="+awkwardPassword); got != awkwardPassword {
			t.Errorf("%s = %q", prompt, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Error("the answer was run as a command")
	}
}

// #439: the secrets were in docker-compose.yml as well, which everybody on the node could read.
func TestTheInstallerKeepsSecretsInThePrivateEnvFile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".env", "docker-compose.yml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const vars = `ADMIN_EMAIL=ops@example.com SERVER_IP=192.0.2.1 SERVER_PRIVATE_IP=10.0.0.1 CONSOLE_BIND=127.0.0.1:3000 HTTP_BIND=127.0.0.1:8080 GRPC_BIND=127.0.0.1:50051 TAKO_SRC_DIR=/opt/tako/src; `
	back := runInstallerLib(t, dir, vars+`write_server_env .env; write_server_compose docker-compose.yml; env_value .env TAKO_AUTH_SECRET`,
		"AUTH_SECRET=s3cret$x\\", "ADMIN_PASSWORD="+awkwardPassword)
	if back != "s3cret$x\\" {
		t.Errorf("a reinstall reads the secret as %q", back)
	}
	compose, _ := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
	if strings.Contains(string(compose), "s3cret") || strings.Contains(string(compose), "pwned") {
		t.Errorf("a secret is in the compose file:\n%s", compose)
	}
	for _, name := range []string{".env", "docker-compose.yml"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v (%v)", name, info.Mode(), err)
		}
	}

	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("docker compose is not here to read the files back")
	}
	cmd := exec.Command("docker", "compose", "config", "--format", "json")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("compose refuses the files: %v", err)
	}
	var config struct {
		Services map[string]struct{ Environment map[string]string }
	}
	if err := json.Unmarshal(out, &config); err != nil {
		t.Fatal(err)
	}
	env := config.Services["server"].Environment
	// config prints a literal $ as $$.
	if got := strings.ReplaceAll(env["TAKO_INITIAL_ADMIN_PASSWORD"], "$$", "$"); got != awkwardPassword {
		t.Errorf("the server gets the password %q, want %q", got, awkwardPassword)
	}
	if got := strings.ReplaceAll(env["TAKO_AUTH_SECRET"], "$$", "$"); got != "s3cret$x\\" {
		t.Errorf("the server gets the secret %q", got)
	}
	if env["TAKO_INITIAL_ADMIN_EMAIL"] != "ops@example.com" || config.Services["traefik"].Environment["TAKO_ACME_EMAIL"] != "ops@example.com" {
		t.Errorf("email = %q", env["TAKO_INITIAL_ADMIN_EMAIL"])
	}
}

// #439
func TestTheWorkerComposeHasNoToken(t *testing.T) {
	if doc := agentCompose(t, "0"); strings.Contains(doc, ":-tok}") {
		t.Errorf("the enrollment token is in the compose file:\n%s", doc)
	}
}
