package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type uninstallEnv struct {
	t       *testing.T
	root    string
	tako    string // TAKO_DIR
	traefik string
	log     string
	bin     string
}

// newUninstallEnv builds a fake host in a temp dir: a docker shim that only logs calls, and a
// TAKO_DIR with the files an installer leaves behind. Nothing outside the temp dir is touched.
func newUninstallEnv(t *testing.T, composeMarker string) *uninstallEnv {
	t.Helper()
	base := t.TempDir()
	e := &uninstallEnv{
		t: t, root: repoRootFromServerAPI(t),
		tako:    filepath.Join(base, "opt", "tako"),
		traefik: filepath.Join(base, "etc", "tako", "traefik"),
		log:     filepath.Join(base, "docker.log"),
		bin:     filepath.Join(base, "bin"),
	}
	for _, d := range []string{e.bin, filepath.Join(e.tako, "data", "sqlite"), filepath.Join(e.tako, "src"), filepath.Join(e.traefik, "dynamic")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, body string) {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(e.tako, "docker-compose.yml"), "services:\n  x:\n    container_name: "+composeMarker+"\n")
	write(filepath.Join(e.tako, ".env"), "TAKO_AUTH_SECRET=keepme\n")
	write(filepath.Join(e.tako, "data", "sqlite", "tako.db"), "db")
	write(filepath.Join(e.traefik, "acme.json"), "{}")
	write(filepath.Join(e.traefik, "dynamic", "route-web.yml"), "http: {}")

	shim := `#!/usr/bin/env bash
echo "$*" >> "$DOCKER_LOG"
case "$1" in
  image)
    [[ "$*" == "image ls -a --digests --format {{.Repository}}:{{.Tag}}@{{.Digest}}" ]] || exit 64
    printf '%s\n' $DOCKER_IMAGES ;;
  ps)
    if [[ "$*" == *"label=tako.service.id"* ]]; then echo tako-app-web-1; fi ;;
  inspect)
    if [[ "$*" == *"-f"* ]]; then echo web-data; exit 0; fi
    for n in $DOCKER_PRESENT; do [[ "$2" == "$n" ]] && exit 0; done; exit 1 ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(e.bin, "docker"), []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *uninstallEnv) env() []string {
	var listed []string
	for _, img := range slices.Concat(takoImages, foreignImages) {
		if name, digest, ok := strings.Cut(img, "@"); ok {
			img = name + ":<none>@" + digest
		} else {
			img += "@<none>"
		}
		listed = append(listed, img)
	}
	return append(os.Environ(),
		"PATH="+e.bin+":"+os.Getenv("PATH"),
		"INSTALL_SH="+filepath.Join(e.root, "install.sh"),
		"T_DIR="+e.tako, "T_TRAEFIK="+e.traefik,
		"DOCKER_LOG="+e.log, "DOCKER_PRESENT=tako-server tako-agent tako-pro",
		"DOCKER_IMAGES="+strings.Join(listed, " "),
	)
}

func (e *uninstallEnv) run(vars, call string) (string, error) {
	script := `TAKO_INSTALLER_LIB_ONLY=1 source "$INSTALL_SH"; TAKO_DIR="$T_DIR"; TAKO_TRAEFIK_ROOT="$T_TRAEFIK"; set +e; ` + vars + "; " + call
	cmd := exec.Command("bash", "-c", script)
	cmd.Env = e.env()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (e *uninstallEnv) dockerCalls() string {
	b, _ := os.ReadFile(e.log)
	return string(b)
}

var (
	takoImages = []string{
		"ghcr.io/gettako/tako-server:v0.9.0", "ghcr.io/gettako/tako-console:v0.9.0",
		"ghcr.io/gettako/tako-agent:v0.9.0", "ghcr.io/gettako/tako-agent:v0.8.0",
		"ghcr.io/gettako/fugu:nightly", "ghcr.io/gettako/fugu@sha256:aaa", "ghcr.io/gettako/tako-pro@sha256:bbb",
		"tako-fugu:nightly", "tako-server:local", "tako-console:local", "tako-agent:local", "tako-agent:rollback",
	}
	foreignImages = []string{
		"postgres:17", "tako-agent-test:dev", "my-tako-server:local",
		"ghcr.io/someone/tako-server:v1", "tako-app-web:latest",
		"traefik:v3.8.3", "crowdsecurity/crowdsec@sha256:ccc", "ghcr.io/someone/fugu:v1",
	}
)

// #687: the images of a release are named after the registry, not tako-<name>:local.
func TestUninstallRemovesTheImagesOfBothChannels(t *testing.T) {
	e := newUninstallEnv(t, "tako-server")
	out, err := e.run("ASSUME_YES=1", "tako_uninstall")
	if err != nil {
		t.Fatalf("uninstall failed: %v\n%s", err, out)
	}
	calls := e.dockerCalls()
	for _, img := range takoImages {
		if !strings.Contains(calls, "rmi -f "+img+"\n") {
			t.Errorf("%s was left behind:\n%s", img, calls)
		}
	}
	for _, img := range foreignImages {
		if strings.Contains(calls, "rmi -f "+img+"\n") {
			t.Errorf("%s is not an image of Tako:\n%s", img, calls)
		}
	}
}

func TestUninstallDryRunListsTheImages(t *testing.T) {
	e := newUninstallEnv(t, "tako-agent")
	out, err := e.run("DRY_RUN=1", "tako_uninstall")
	if err != nil {
		t.Fatalf("dry run failed: %v\n%s", err, out)
	}
	for _, img := range takoImages {
		if !strings.Contains(out, img) {
			t.Errorf("the dry run does not show %s:\n%s", img, out)
		}
	}
	if strings.Contains(e.dockerCalls(), "rmi") {
		t.Errorf("the dry run removed an image:\n%s", e.dockerCalls())
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestUninstallMasterKeepsDataByDefault(t *testing.T) {
	e := newUninstallEnv(t, "tako-server")
	out, err := e.run("ASSUME_YES=1", "tako_uninstall")
	if err != nil {
		t.Fatalf("uninstall failed: %v\n%s", err, out)
	}
	calls := e.dockerCalls()
	for _, want := range []string{"rm -f tako-app-web-1", "compose -f " + filepath.Join(e.tako, "docker-compose.yml"), "down --remove-orphans", "network rm tako-network", "rmi -f tako-agent:local"} {
		if !strings.Contains(calls, want) {
			t.Errorf("expected docker call containing %q, got:\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "volume rm") {
		t.Errorf("service volumes must be kept without --purge:\n%s", calls)
	}
	for _, kept := range []string{filepath.Join(e.tako, "data", "sqlite", "tako.db"), filepath.Join(e.tako, ".env"), filepath.Join(e.traefik, "acme.json")} {
		if !exists(kept) {
			t.Errorf("%s must survive a default uninstall", kept)
		}
	}
	for _, gone := range []string{filepath.Join(e.tako, "src"), filepath.Join(e.tako, "docker-compose.yml"), filepath.Join(e.traefik, "dynamic", "route-web.yml")} {
		if exists(gone) {
			t.Errorf("%s should have been removed", gone)
		}
	}
	if !strings.Contains(out, "Workers enrolled to this master") {
		t.Errorf("master uninstall must warn about orphaned workers:\n%s", out)
	}
}

func TestUninstallPurgeRemovesEverythingIncludingServiceVolumes(t *testing.T) {
	e := newUninstallEnv(t, "tako-server")
	out, err := e.run("ASSUME_YES=1; PURGE=1", "tako_uninstall")
	if err != nil {
		t.Fatalf("purge failed: %v\n%s", err, out)
	}
	if !strings.Contains(e.dockerCalls(), "volume rm -f web-data") {
		t.Errorf("purge must remove volumes mounted by deployed services:\n%s", e.dockerCalls())
	}
	// #704: Tako Pro runs beside the master, outside of the compose file.
	for _, want := range []string{"rm -f -v tako-pro\n", "volume rm -f tako-fugu-policy tako-fugu-crowdsec tako-pro\n"} {
		if !strings.Contains(e.dockerCalls(), want) {
			t.Errorf("expected docker call %q, got:\n%s", want, e.dockerCalls())
		}
	}
	if exists(e.tako) || exists(e.traefik) {
		t.Errorf("purge must delete %s and %s", e.tako, e.traefik)
	}
}

func TestUninstallDryRunChangesNothing(t *testing.T) {
	e := newUninstallEnv(t, "tako-agent")
	out, err := e.run("DRY_RUN=1; PURGE=1", "tako_uninstall")
	if err != nil {
		t.Fatalf("dry run failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "dry run") || !strings.Contains(out, "worker") {
		t.Errorf("dry run should announce itself and detect the worker:\n%s", out)
	}
	for _, mutating := range []string{"rm ", "down", "rmi", "network rm", "volume rm"} {
		if strings.Contains(e.dockerCalls(), mutating) {
			t.Errorf("dry run executed a mutating docker call %q:\n%s", mutating, e.dockerCalls())
		}
	}
	if !exists(filepath.Join(e.tako, "data", "sqlite", "tako.db")) || !exists(filepath.Join(e.tako, "src")) {
		t.Error("dry run deleted files")
	}
}

func TestUninstallWithoutTerminalOrYesRefuses(t *testing.T) {
	e := newUninstallEnv(t, "tako-server")
	// setsid detaches from any controlling terminal, as under `curl | bash` in CI or cron.
	cmd := exec.Command("setsid", "-w", "bash", "-c", `TAKO_INSTALLER_LIB_ONLY=1 source "$INSTALL_SH"; TAKO_DIR="$T_DIR"; TAKO_TRAEFIK_ROOT="$T_TRAEFIK"; tako_uninstall </dev/null || echo "exit=$?"`)
	cmd.Env = e.env()
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "exit=1") || strings.Contains(e.dockerCalls(), "rm -f") {
		t.Fatalf("must refuse to act without confirmation:\n%s\n%s", out, e.dockerCalls())
	}
	if !exists(filepath.Join(e.tako, "docker-compose.yml")) {
		t.Error("nothing may be touched when confirmation is missing")
	}
}

func TestUninstallNothingInstalled(t *testing.T) {
	e := newUninstallEnv(t, "unrelated")
	_ = os.Remove(filepath.Join(e.tako, "docker-compose.yml"))
	out, err := e.run("ASSUME_YES=1", "tako_uninstall")
	if err != nil || !strings.Contains(out, "Nothing to do") {
		t.Fatalf("expected a clean no-op, got err=%v\n%s", err, out)
	}
}

// safe_rm_dir is the only place that runs rm -rf on a user-influenced path (TAKO_DIR); it must
// refuse anything that is not clearly a Tako directory. The function body is exercised in dry-run
// mode so a regression cannot delete anything.
func TestSafeRmDirRefusesDangerousPaths(t *testing.T) {
	e := newUninstallEnv(t, "tako-server")
	for _, bad := range []string{"/", "/opt", "/etc", "/home/user", "relative/tako", ""} {
		out, err := e.run("DRY_RUN=1", `safe_rm_dir "`+bad+`"; echo "rc=$?"`)
		if err != nil || !strings.Contains(out, "rc=1") || strings.Contains(out, "[dry-run] rm") {
			t.Errorf("safe_rm_dir must refuse %q, got:\n%s", bad, out)
		}
	}
	out, _ := e.run("DRY_RUN=1", `safe_rm_dir "`+e.tako+`"; echo "rc=$?"`)
	if !strings.Contains(out, "rc=0") {
		t.Errorf("safe_rm_dir should accept a tako directory:\n%s", out)
	}
}

// #590: new installs have compose.yaml.
func TestUninstallFindsTheNewComposeName(t *testing.T) {
	e := newUninstallEnv(t, "")
	compose := filepath.Join(e.tako, "compose.yaml")
	if err := os.WriteFile(filepath.Join(e.tako, "docker-compose.yml"), []byte("container_name: tako-server\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(e.tako, "docker-compose.yml"), compose); err != nil {
		t.Fatal(err)
	}
	out, err := e.run("ASSUME_YES=1", "tako_uninstall")
	if err != nil {
		t.Fatalf("uninstall failed: %v\n%s", err, out)
	}
	if calls := e.dockerCalls(); !strings.Contains(calls, "compose -f "+compose) || exists(compose) {
		t.Errorf("the stack has to be stopped and its file removed:\n%s", calls)
	}
}
