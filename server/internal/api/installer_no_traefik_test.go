package api

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// agentCompose renders the worker compose file through the installer's own function.
func agentCompose(t *testing.T, noTraefik string) string {
	t.Helper()
	root := repoRootFromServerAPI(t)
	out := filepath.Join(t.TempDir(), "docker-compose.yml")
	script := fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q; TAKO_SRC_DIR=/opt/tako/src MASTER_URL=m:50051 AGENT_TOKEN=tok CA_FINGERPRINT=fp NODE_NAME=w1 NODE_IP=1.1.1.1 NODE_PRIVATE_IP=10.0.0.1 NO_TRAEFIK=%s write_agent_compose %q`, filepath.Join(root, "install.sh"), noTraefik, out)
	if b, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("write_agent_compose failed: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func composeServiceNames(t *testing.T, doc string) map[string]bool {
	t.Helper()
	var parsed struct {
		Services map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("generated compose is not valid YAML: %v\n%s", err, doc)
	}
	names := map[string]bool{}
	for n := range parsed.Services {
		names[n] = true
	}
	return names
}

func TestWorkerComposeWithoutTraefik(t *testing.T) {
	doc := agentCompose(t, "1")
	if svcs := composeServiceNames(t, doc); !svcs["agent"] || svcs["traefik"] || len(svcs) != 1 {
		t.Fatalf("--no-traefik must leave only the agent, got %v", svcs)
	}
	if strings.Contains(doc, "tako-traefik") || strings.Contains(doc, "80:80") || strings.Contains(doc, "443:443") {
		t.Errorf("no-traefik compose must not mention or bind Traefik:\n%s", doc)
	}
	if !strings.Contains(doc, "TAKO_INGRESS=disabled") {
		t.Errorf("agent must be told ingress is disabled:\n%s", doc)
	}
}

func TestWorkerComposeWithTraefikIsUnchangedDefault(t *testing.T) {
	doc := agentCompose(t, "0")
	if svcs := composeServiceNames(t, doc); !svcs["agent"] || !svcs["traefik"] {
		t.Fatalf("default worker needs agent and traefik, got %v", svcs)
	}
	if !strings.Contains(doc, `"80:80"`) || !strings.Contains(doc, `"443:443"`) || strings.Contains(doc, "TAKO_INGRESS") {
		t.Errorf("default worker keeps ports 80/443 and no ingress override:\n%s", doc)
	}
}

func TestEnableTraefikLaterKeepsTheAgentService(t *testing.T) {
	root := repoRootFromServerAPI(t)
	compose := filepath.Join(t.TempDir(), "docker-compose.yml")
	if err := os.WriteFile(compose, []byte(agentCompose(t, "1")), 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q; add_traefik_to_compose %q`, filepath.Join(root, "install.sh"), compose)
	if b, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("add_traefik_to_compose failed: %v\n%s", err, b)
	}
	got, _ := os.ReadFile(compose)
	svcs := composeServiceNames(t, string(got))
	if !svcs["agent"] || !svcs["traefik"] {
		t.Fatalf("expected agent + traefik after enabling, got %v", svcs)
	}
	if strings.Contains(string(got), "TAKO_INGRESS=disabled") {
		t.Errorf("ingress override must be removed:\n%s", got)
	}
	// Enrollment settings stay, so the agent keeps its identity and needs no new token.
	for _, keep := range []string{"./data/agent:/data", "TAKO_ENROLL_TOKEN", "TAKO_STATE_FILE=/data/agent.json"} {
		if !strings.Contains(string(got), keep) {
			t.Errorf("agent config lost %q:\n%s", keep, got)
		}
	}
}

func TestPreflightHintDependsOnMode(t *testing.T) {
	root := repoRootFromServerAPI(t)
	run := func(isAgent string) string {
		script := fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q; IS_AGENT=%s; check_port_listener() { echo "nginx"; }; preflight_port_check 80`, filepath.Join(root, "install.sh"), isAgent)
		b, err := exec.Command("bash", "-c", script).CombinedOutput()
		if err == nil {
			t.Fatalf("preflight must fail on a busy port:\n%s", b)
		}
		return string(b)
	}
	agent := run("1")
	if !strings.Contains(agent, "--no-traefik") || strings.Contains(agent, "--skip-port-check") {
		t.Errorf("worker preflight must suggest --no-traefik, not --skip-port-check:\n%s", agent)
	}
	if master := run("0"); !strings.Contains(master, "--skip-port-check") || strings.Contains(master, "--no-traefik") {
		t.Errorf("master preflight keeps its original hint:\n%s", master)
	}
}

func TestNoTraefikIsRejectedOnMaster(t *testing.T) {
	root := repoRootFromServerAPI(t)
	// Piped through stdin so the script name does not make it think it is the agent installer.
	cmd := exec.Command("bash", "-c", fmt.Sprintf(`cat %q | bash -s -- --no-traefik`, filepath.Join(root, "install.sh")))
	cmd.Env = append(os.Environ(), "TAKO_MODE=")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "only for worker nodes") {
		t.Fatalf("master install with --no-traefik must fail clearly, err=%v:\n%s", err, out)
	}
}

func TestUninstallWorkerWithoutTraefik(t *testing.T) {
	e := newUninstallEnv(t, "tako-agent")
	out, err := e.run(`ASSUME_YES=1; export DOCKER_PRESENT="tako-agent"`, "tako_uninstall")
	if err != nil {
		t.Fatalf("uninstall failed: %v\n%s", err, out)
	}
	calls := e.dockerCalls()
	if !strings.Contains(out, "Tako worker uninstall") || !strings.Contains(calls, "down --remove-orphans") || !strings.Contains(calls, "rm -f -v tako-agent") {
		t.Errorf("worker without Traefik must uninstall cleanly:\n%s\n%s", out, calls)
	}
	if exists(filepath.Join(e.tako, "docker-compose.yml")) {
		t.Errorf("compose file should be removed")
	}
}
