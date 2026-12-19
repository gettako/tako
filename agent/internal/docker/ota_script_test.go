package docker

import (
	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// otaRig runs ota.sh against fake git, docker and curl binaries, so the control flow (what is
// built, recreated and restored, and what the status file says) is tested without Docker.
type otaRig struct {
	t   *testing.T
	dir string
}

const fakeGit = `#!/bin/sh
d=$FAKE_DIR
[ "$1" = "-C" ] && shift 2
case "$1" in
rev-parse) case "$2" in HEAD) cat $d/head;; *) [ -f $d/known ] && cat $d/known || exit 1;; esac;;
fetch) exit 0;;
reset) for last; do :; done; echo "$last" >$d/head; echo "git reset $last" >>$d/calls;;
esac
`

const fakeDocker = `#!/bin/sh
d=$FAKE_DIR
echo "docker $*" >>$d/calls
case "$1" in
tag) case "$3" in *:local) touch $d/restored;; esac; exit 0;;
inspect)
	case "$*" in
	*State.Running*) for last; do :; done; [ "$FAKE_BAD" = "${last#tako-}" ] && [ ! -f $d/restored ] && { echo "false 3"; exit 0; }; echo "true 0";;
	*) echo 172.18.0.2;;
	esac;;
compose)
	case "$2" in
	build) [ -n "$FAKE_BUILD_FAIL" ] && exit 1; exit 0;;
	up) case "$*" in *agent*) [ -z "$FAKE_NO_CONFIRM" ] && [ ! -f $d/restored ] && cat $d/known >$FAKE_CONFIRM;; esac; exit 0;;
	esac;;
esac
`

func newOTARig(t *testing.T) *otaRig {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o755))
	must(t, os.MkdirAll(filepath.Join(dir, "fake"), 0o755))
	must(t, os.MkdirAll(filepath.Join(dir, "data", "agent"), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "git"), []byte(fakeGit), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "curl"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "fake", "head"), []byte("oldoldold\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "fake", "known"), []byte("newnewnew\n"), 0o644))
	return &otaRig{t: t, dir: dir}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (r *otaRig) run(env ...string) (exit int, status map[string]string, calls string) {
	cmd := exec.Command("sh", "ota.sh")
	cmd.Env = append([]string{
		"PATH=" + filepath.Join(r.dir, "bin") + ":/usr/bin:/bin",
		"FAKE_DIR=" + filepath.Join(r.dir, "fake"),
		"FAKE_CONFIRM=" + filepath.Join(r.dir, "data", "agent", "ota-confirmed"),
		"TAKO_DIR=" + r.dir, "TARGET=newnewnew", "SERVICES=server console agent",
		"OTA_STABLE_SECONDS=0", "OTA_HEALTH_SECONDS=3", "OTA_CONFIRM_SECONDS=3",
	}, env...)
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		exit = ee.ExitCode()
	} else if err != nil {
		r.t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(r.dir, "update", "status.json"))
	status = map[string]string{}
	_ = json.Unmarshal(b, &status)
	c, _ := os.ReadFile(filepath.Join(r.dir, "fake", "calls"))
	return exit, status, string(c)
}

func TestOTAScriptHappyPath(t *testing.T) {
	r := newOTARig(t)
	exit, st, calls := r.run()
	if exit != 0 || st["state"] != "done" || st["from"] != "oldoldold" || st["target"] != "newnewnew" {
		t.Fatalf("exit %d status %v\n%s", exit, st, calls)
	}
	// The build happens first, with every container still running, then each service is recreated alone, in order.
	build := strings.Index(calls, "compose build")
	s, c, a := strings.Index(calls, "up -d --no-build --no-deps server"), strings.Index(calls, "--no-deps console"), strings.Index(calls, "--no-deps agent")
	if !(build >= 0 && build < s && s < c && c < a) {
		t.Fatalf("wrong order:\n%s", calls)
	}
	if !strings.Contains(calls, "TAKO_COMMIT=newnewnew") || !strings.Contains(calls, "TAKO_CHANNEL=nightly") || !strings.Contains(calls, "tag tako-agent:local tako-agent:rollback") {
		t.Fatalf("missing build arg or rollback tag:\n%s", calls)
	}
}

func TestOTAScriptAlreadyCurrent(t *testing.T) {
	r := newOTARig(t)
	must(t, os.WriteFile(filepath.Join(r.dir, "fake", "head"), []byte("newnewnew\n"), 0o644))
	exit, st, calls := r.run()
	if exit != 0 || st["state"] != "done" || strings.Contains(calls, "compose") {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}
}

func TestOTAScriptBuildFailureTouchesNothing(t *testing.T) {
	r := newOTARig(t)
	exit, st, calls := r.run("FAKE_BUILD_FAIL=1")
	if exit != 1 || st["state"] != "failed" || !strings.Contains(st["message"], "nothing was restarted") {
		t.Fatalf("exit %d %v", exit, st)
	}
	if strings.Contains(calls, "compose up") || !strings.Contains(calls, "git reset oldoldold") {
		t.Fatalf("a failed build must not recreate anything and must restore the checkout:\n%s", calls)
	}
}

func TestOTAScriptRollsBackWhenAServiceIsUnhealthy(t *testing.T) {
	r := newOTARig(t)
	exit, st, calls := r.run("FAKE_BAD=console")
	if exit != 1 || st["state"] != "rolled_back" || !strings.Contains(st["message"], "console") {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}
	// The verdict carries the updater's own log, so the console can show why without a shell.
	if !strings.Contains(st["log"], "recreating console") || !strings.Contains(st["log"], "rolling_back") {
		t.Fatalf("a rollback must carry the log tail: %q", st["log"])
	}
	if !strings.Contains(calls, "git reset oldoldold") || !strings.Contains(calls, "tag tako-server:rollback tako-server:local") {
		t.Fatalf("rollback must restore the checkout and the previous images:\n%s", calls)
	}
	if strings.Contains(calls, "--no-deps agent") && strings.Index(calls, "--no-deps agent") < strings.Index(calls, "git reset oldoldold") {
		t.Fatalf("agent must not be recreated after console failed:\n%s", calls)
	}
}

func TestOTAScriptRollsBackWhenAgentNeverReconnects(t *testing.T) {
	r := newOTARig(t)
	exit, st, _ := r.run("FAKE_NO_CONFIRM=1")
	if exit != 1 || st["state"] != "rolled_back" || !strings.Contains(st["message"], "agent") {
		t.Fatalf("exit %d %v", exit, st)
	}
}

func TestOTACommandCarriesTheScriptAndRejectsBadCommits(t *testing.T) {
	cmd, err := otaCommand("43ddb30aa11b", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd, `SERVICES="server console agent"`) || !strings.Contains(cmd, "TARGET=43ddb30aa11b") || !strings.Contains(cmd, "ota-status.json") {
		t.Fatal(cmd)
	}
	worker, _ := otaCommand("43ddb30aa11b", false)
	if !strings.Contains(worker, `SERVICES="agent"`) || strings.Contains(worker, "server console") {
		t.Fatal(worker)
	}
	for _, bad := range []string{"", "main", "abc; rm -rf /", "ABCDEF1", "12345"} {
		if _, err := otaCommand(bad, false); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

const preflightDocker = `#!/bin/sh
case "$1" in
info) [ -n "$FAKE_NO_DAEMON" ] && exit 1; echo /var/lib/docker;;
compose) exit 0;;
system) [ -n "$FAKE_BAD_CACHE" ] && exit 1; exit 0;;
esac
`

func runPreflight(t *testing.T, env ...string) (int, string) {
	r := newOTARig(t)
	must(t, os.MkdirAll(filepath.Join(r.dir, "src", ".git"), 0o755))
	must(t, os.WriteFile(filepath.Join(r.dir, "docker-compose.yml"), nil, 0o644))
	bin := filepath.Join(r.dir, "bin")
	must(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(preflightDocker), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n[ -n \"$FAKE_NO_ORIGIN\" ] && exit 2; exit 0\n"), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "df"), []byte("#!/bin/sh\necho Filesystem\necho x 1 1 ${FAKE_FREE_KB:-9999999} 1% /\n"), 0o755))
	cmd := exec.Command("sh", "preflight.sh")
	cmd.Env = append([]string{"PATH=" + bin + ":/usr/bin:/bin", "TAKO_DIR=" + r.dir}, env...)
	out, err := cmd.CombinedOutput()
	exit := 0
	if ee, ok := err.(*exec.ExitError); ok {
		exit = ee.ExitCode()
	}
	return exit, strings.TrimSpace(string(out))
}

func TestPreflightScript(t *testing.T) {
	cases := []struct {
		name, want string
		env        []string
		exit       int
	}{
		{"healthy node", "ok", nil, 0},
		{"docker daemon down", "docker daemon does not answer", []string{"FAKE_NO_DAEMON=1"}, 1},
		{"origin unreachable", "cannot reach origin", []string{"FAKE_NO_ORIGIN=1"}, 1},
		{"disk nearly full", "MB free", []string{"FAKE_FREE_KB=500000"}, 1},
		{"build cache unreadable", "cache looks unhealthy", []string{"FAKE_BAD_CACHE=1"}, 1},
	}
	for _, c := range cases {
		exit, out := runPreflight(t, c.env...)
		if exit != c.exit || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, out %q, want %q", c.name, exit, out, c.want)
		}
	}
}
