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

// installerLib runs a snippet with the installer's functions loaded and returns its output.
func installerLib(t *testing.T, snippet string) (string, error) {
	t.Helper()
	root := repoRootFromServerAPI(t)
	script := fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q; %s`, filepath.Join(root, "install.sh"), snippet)
	b, err := exec.Command("bash", "-c", script).CombinedOutput()
	return string(b), err
}

func agentServiceOf(t *testing.T, doc string) map[string]any {
	t.Helper()
	var parsed struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("compose does not parse: %v\n%s", err, doc)
	}
	agent, ok := parsed.Services["agent"]
	if !ok {
		t.Fatalf("no agent service in\n%s", doc)
	}
	return agent
}

func TestStableWorkerComposePullsTheReleaseImage(t *testing.T) {
	root := repoRootFromServerAPI(t)
	out := filepath.Join(t.TempDir(), "docker-compose.yml")
	script := fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q; CHANNEL=stable TAKO_VERSION_TAG=v0.3.1 MASTER_URL=m:50051 AGENT_TOKEN=tok CA_FINGERPRINT=fp NODE_NAME=w1 NODE_IP=1.1.1.1 NODE_PRIVATE_IP=10.0.0.1 write_agent_compose %q`, filepath.Join(root, "install.sh"), out)
	if b, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("write_agent_compose failed: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	agent := agentServiceOf(t, string(b))
	if agent["image"] != "ghcr.io/gettako/tako-agent:v0.3.1" {
		t.Fatalf("image = %v", agent["image"])
	}
	if _, building := agent["build"]; building {
		t.Fatalf("a stable node must not build from source: %v", agent["build"])
	}
}

func TestNightlyWorkerComposeStillBuildsFromSource(t *testing.T) {
	agent := agentServiceOf(t, agentCompose(t, "0"))
	if agent["image"] != "tako-agent:local" {
		t.Fatalf("image = %v", agent["image"])
	}
	build, ok := agent["build"].(map[string]any)
	if !ok || build["dockerfile"] != "agent/Dockerfile" || build["context"] != "/opt/tako/src" {
		t.Fatalf("build = %v", agent["build"])
	}
}

func TestConsoleImageLinesUseTheConsoleContext(t *testing.T) {
	out, err := installerLib(t, `CHANNEL=nightly tako_image_lines console Dockerfile /opt/tako/src/console`)
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{"context: /opt/tako/src/console", "dockerfile: Dockerfile", "image: tako-console:local"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	out, err = installerLib(t, `CHANNEL=stable TAKO_VERSION_TAG=v1.2.3 tako_image_lines console Dockerfile ignored`)
	if err != nil || strings.TrimSpace(out) != "image: ghcr.io/gettako/tako-console:v1.2.3" {
		t.Fatalf("stable lines = %q (%v)", out, err)
	}
}

func TestFirstReleaseTagTakesTheNewestIncludingPreReleases(t *testing.T) {
	listing := `[{"url":"x","tag_name": "v0.3.1","prerelease": true},{"tag_name":"v0.3.0","prerelease":true}]`
	out, err := installerLib(t, fmt.Sprintf(`echo '%s' | first_release_tag`, listing))
	if err != nil || strings.TrimSpace(out) != "v0.3.1" {
		t.Fatalf("tag = %q (%v)", out, err)
	}
	out, _ = installerLib(t, `echo '[]' | first_release_tag`)
	if strings.TrimSpace(out) != "" {
		t.Fatalf("an empty listing gave %q", out)
	}
}

func TestVersionTagValidation(t *testing.T) {
	for tag, ok := range map[string]bool{
		"v0.3.1": true, "v1.0.0-rc.1": true, "0.3.1": false, "v1": false,
		"v1.2.3;rm -rf /": false, "latest": false, "": false,
	} {
		_, err := installerLib(t, fmt.Sprintf(`valid_version_tag %q`, tag))
		if (err == nil) != ok {
			t.Errorf("valid_version_tag(%q) ok=%v, want %v", tag, err == nil, ok)
		}
	}
}

func TestRecordedChannel(t *testing.T) {
	dir := t.TempDir()
	if out, _ := installerLib(t, fmt.Sprintf(`recorded_channel %q`, dir)); strings.TrimSpace(out) != "" {
		t.Fatalf("an empty directory has channel %q", out)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, _ := installerLib(t, fmt.Sprintf(`recorded_channel %q`, dir)); strings.TrimSpace(out) != "nightly" {
		t.Fatalf("an install with a source checkout and no state file is %q, want nightly", out)
	}
	if out, err := installerLib(t, fmt.Sprintf(`record_channel %q stable v0.3.1; recorded_channel %q; cat %q/channel`, dir, dir, dir)); err != nil || !strings.Contains(out, "stable") || !strings.Contains(out, "version=v0.3.1") {
		t.Fatalf("state file round trip: %q (%v)", out, err)
	}
}

// runInstaller runs the installer as a non-root user; every case below must stop before it
// needs root or Docker.
func runInstaller(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	root := repoRootFromServerAPI(t)
	cmd := exec.Command("bash", append([]string{filepath.Join(root, "install.sh"), "--dir", dir}, args...)...)
	cmd.Dir = t.TempDir()
	b, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(b), code
}

func TestInstallerRefusesToSwitchChannels(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "channel"), []byte("channel=stable\nversion=v0.3.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := runInstaller(t, dir, "--nightly")
	if code != 1 || !strings.Contains(out, "runs the stable channel") || !strings.Contains(out, "Update Tako Platform Core") || !strings.Contains(out, "--purge") {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}

	nightly := t.TempDir()
	if err := os.WriteFile(filepath.Join(nightly, "channel"), []byte("channel=nightly\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code = runInstaller(t, nightly, "--version", "v0.3.1")
	if code != 1 || !strings.Contains(out, "runs the nightly channel") {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}
}

func TestInstallerRejectsBadChannelInput(t *testing.T) {
	for name, args := range map[string][]string{
		"version with nightly": {"--nightly", "--version", "v0.3.1"},
		"version with branch":  {"--branch", "dev", "--version", "v0.3.1"},
		"malformed version":    {"--version", "latest"},
	} {
		out, code := runInstaller(t, t.TempDir(), args...)
		if code != 1 || !strings.Contains(out, "[ERROR]") {
			t.Errorf("%s: exit %d, output:\n%s", name, code, out)
		}
	}
}

// Without a controlling terminal (curl | bash from cron, CI or ssh without -t) /dev/tty exists
// as a device but cannot be opened. The prompts must take their defaults then, not die.
func TestInstallerPromptsUseDefaultsWithoutATerminal(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid not available")
	}
	root := repoRootFromServerAPI(t)
	script := `TAKO_INSTALLER_LIB_ONLY=1 source "$1"
set -e
prompt_input "Server IP" "10.0.0.5" IP
prompt_secret "Password" "generated" PASS
echo "IP=$IP PASS=$PASS"`
	cmd := exec.Command("setsid", "-w", "bash", "-c", script, "x", filepath.Join(root, "install.sh"))
	cmd.Stdin = nil // /dev/null
	b, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(b), "IP=10.0.0.5 PASS=generated") || strings.Contains(string(b), "/dev/tty") {
		t.Fatalf("err %v, output:\n%s", err, b)
	}
}

func TestNightlyInstallTakesFinishedImages(t *testing.T) {
	const fakes = `git() { case "$*" in *rev-parse*) echo c0ffee;; esac; }; record_channel() { echo "recorded $2"; }; CHANNEL=nightly TAKO_DIR=/tmp TAKO_SRC_DIR=/nowhere; `
	out, err := installerLib(t, fakes+`docker() { echo "docker $*"; }; fetch_tako_images server agent`)
	if err != nil || strings.Contains(out, "compose build") || !strings.Contains(out, "docker tag ghcr.io/gettako/tako-agent:nightly-c0ffee tako-agent:local") || !strings.Contains(out, "recorded nightly") {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = installerLib(t, fakes+`docker() { echo "docker $*"; [ "$1" != pull ]; }; fetch_tako_images server agent`)
	if err != nil || !strings.Contains(out, "docker compose build") || strings.Contains(out, "docker tag") || !strings.Contains(out, "TAKO_COMMIT=c0ffee") {
		t.Fatalf("without images: %v\n%s", err, out)
	}
	// Changes that are not committed are what somebody wants to run.
	out, err = installerLib(t, `git() { echo c0ffee; }; record_channel() { :; }; CHANNEL=nightly TAKO_DIR=/tmp TAKO_SRC_DIR=/nowhere; docker() { echo "docker $*"; }; fetch_tako_images agent`)
	if err != nil || !strings.Contains(out, "docker compose build") || strings.Contains(out, "docker pull") {
		t.Fatalf("a changed checkout: %v\n%s", err, out)
	}
}

func TestNewestNightlyCommit(t *testing.T) {
	sha := strings.Repeat("ab12", 10)
	for answer, want := range map[string]string{
		`{"workflow_runs": [{"id": 1, "head_sha": "` + sha + `", "x": 1}]}`: sha,
		`{"workflow_runs": []}`: "", `{"message":"Not Found"}`: "", `"head_sha": "main; rm -rf /"`: "",
	} {
		out, _ := installerLib(t, fmt.Sprintf(`echo '%s' | first_head_sha`, answer))
		if strings.TrimSpace(out) != want {
			t.Errorf("%s: %q", answer, out)
		}
	}
}
