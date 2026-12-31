package docker

import (
	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
clone) for last; do :; done; [ -n "$FAKE_CLONE_FAIL" ] && exit 1; mkdir -p "$last/.git"; echo "git clone $*" >>$d/calls;;
reset) for last; do :; done; echo "$last" >$d/head; echo "git reset $last" >>$d/calls;;
esac
`

const fakeDocker = `#!/bin/sh
d=$FAKE_DIR
echo "docker $*" >>$d/calls
case "$1" in
pull)
	case "$*" in *:nightly-*) case " $FAKE_NIGHTLY " in *" $(echo "$*" | sed 's/.*tako-\(.*\):.*/\1/') "*) exit 0;; *) exit 1;; esac;; esac
	[ -n "$FAKE_PULL_FAIL" ] && exit 1; exit 0;;
tag)
	case "$2 $3" in ghcr.io/gettako/tako-server:nightly-newnewnew\ tako-server:local | ghcr.io/gettako/tako-console:nightly-newnewnew\ tako-console:local | ghcr.io/gettako/tako-agent:nightly-newnewnew\ tako-agent:local) ;; tako-*:local\ tako-*:rollback | tako-*:rollback\ tako-*:local) ;; *) exit 64;; esac
	[ "$FAKE_TAG_FAIL" = "$2" ] && exit 1
	case "$2" in *:rollback) [ -n "$FAKE_NO_ROLLBACK_IMAGE" ] && exit 1; touch $d/restored;; esac; exit 0;;
image)
	[ "$2 ${3%-*}" = "rm ghcr.io/gettako/tako-server:nightly" ] || [ "$2 ${3%-*}" = "rm ghcr.io/gettako/tako-console:nightly" ] || [ "$2 ${3%-*}" = "rm ghcr.io/gettako/tako-agent:nightly" ] && exit 0
	[ "$2" = inspect ] || exit 64
	[ -f $d/kept ]; exit $?;;
inspect)
	for last; do :; done
	case "$last" in tako-server | tako-console | tako-agent) name=${last#tako-};; *) exit 1;; esac
	case "$*" in
	*State.Status*) # asked only about the containers a rollback brought back
		[ "$FAKE_RESTORED_DOWN" = "$name" ] && { echo "exited 0"; exit 0; }
		[ "$FAKE_RESTORED_LOOPS" = "$name" ] && { echo x >>$d/restarts; echo "running $(wc -l <$d/restarts)"; exit 0; }
		echo "running 4";; # it restarted long before this update
	*.Image*) [ "$FAKE_WRONG_IMAGE" = "$name" ] && [ -f $d/restored ] && { echo sha256:new; exit 0; }; echo sha256:old;;
	*State.Running*) [ "$FAKE_BAD" = "${last#tako-}" ] && [ ! -f $d/restored ] && { echo "false 3"; exit 0; }; echo "true 0";;
	*.IPAddress*) echo 172.18.0.2;;
	*) exit 64;;
	esac;;
compose)
	case "$2" in
	build)
		[ -n "$FAKE_SLOW_BUILD" ] && { cp $TAKO_DIR/update/status.json $d/before; sleep 3; cp $TAKO_DIR/update/status.json $d/during; }
		[ -n "$FAKE_BUILD_FAIL" ] && exit 1; exit 0;;
	up) [ -n "$FAKE_PREV_TAG" ] && grep -q ":$FAKE_PREV_TAG" $TAKO_DIR/docker-compose.yml && touch $d/restored
		case "$*" in *agent*) [ -z "$FAKE_NO_CONFIRM" ] && [ ! -f $d/restored ] && cat $d/known >$FAKE_CONFIRM;; esac; exit 0;;
	*) exit 64;;
	esac;;
*) exit 64;;
esac
`

const fakeCurl = `#!/bin/sh
for last; do :; done
case "$last" in http://172.18.0.2:8080/health | https://ghcr.io/*) ;; *) exit 64;; esac
[ -n "$FAKE_RESTORED_UNHEALTHY" ] && [ -f $FAKE_DIR/restored ] && exit 22
exit 0
`

func newOTARig(t *testing.T) *otaRig {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o755))
	must(t, os.MkdirAll(filepath.Join(dir, "fake"), 0o755))
	must(t, os.MkdirAll(filepath.Join(dir, "data", "agent"), 0o755))
	must(t, os.MkdirAll(filepath.Join(dir, "src", ".git"), 0o755)) // an install that builds from git has a checkout
	must(t, os.WriteFile(filepath.Join(bin, "git"), []byte(fakeGit), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "curl"), []byte(fakeCurl), 0o755))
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

// The images of a commit come from the registry, and what is missing there is built as before.
func TestOTAScriptPrefersFinishedImages(t *testing.T) {
	r := newOTARig(t)
	exit, st, calls := r.run("FAKE_NIGHTLY=server console agent")
	if exit != 0 || st["state"] != "done" || strings.Contains(calls, "compose build") {
		t.Fatalf("exit %d status %v\n%s", exit, st, calls)
	}
	kept := strings.Index(calls, "tag tako-server:local tako-server:rollback")
	taken := strings.Index(calls, "tag ghcr.io/gettako/tako-server:nightly-newnewnew tako-server:local")
	up := strings.Index(calls, "up -d --no-build --no-deps server")
	if kept < 0 || kept > taken || taken > up {
		t.Fatalf("wrong order:\n%s", calls)
	}

	r = newOTARig(t)
	exit, st, calls = r.run("FAKE_NIGHTLY=server agent")
	if exit != 0 || st["state"] != "done" || !strings.Contains(calls, "compose build") || strings.Contains(calls, "tag ghcr.io") {
		t.Fatalf("a missing image: exit %d status %v\n%s", exit, st, calls)
	}

	r = newOTARig(t)
	exit, st, calls = r.run("FAKE_NIGHTLY=server console agent", "FAKE_BAD=console")
	if exit == 0 || st["state"] != "rolled_back" || !strings.Contains(calls, "tag tako-server:rollback tako-server:local") {
		t.Fatalf("a bad image: exit %d status %v\n%s", exit, st, calls)
	}
}

func TestOTAScriptAlreadyCurrent(t *testing.T) {
	r := newOTARig(t)
	must(t, os.WriteFile(filepath.Join(r.dir, "fake", "head"), []byte("newnewnew\n"), 0o644))
	r.agentRuns("newnewnew")
	exit, st, calls := r.run()
	if exit != 0 || st["state"] != "done" || strings.Contains(calls, "compose") {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}
}

// agentRuns leaves the note of an agent built from commit.
func (r *otaRig) agentRuns(commit string) {
	must(r.t, os.WriteFile(filepath.Join(r.dir, "data", "agent", "ota-confirmed"), []byte(commit+"\n"), 0o644))
}

// Regression test for #265: after a power cut the checkout was on the target already, so the retry
// said done while the old containers were still running.
func TestOTAScriptFinishesAnUpdateThatWasCutShort(t *testing.T) {
	rig := func(t *testing.T) *otaRig {
		r := newOTARig(t)
		must(t, os.WriteFile(filepath.Join(r.dir, "fake", "head"), []byte("newnewnew\n"), 0o644))
		must(t, os.WriteFile(filepath.Join(r.dir, "fake", "kept"), nil, 0o644))
		r.agentRuns("oldoldold")
		return r
	}
	exit, st, calls := rig(t).run()
	if exit != 0 || st["state"] != "done" || st["from"] != "oldoldold" || !strings.Contains(calls, "compose build") || !strings.Contains(calls, "--no-deps agent") {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}
	if strings.Contains(calls, "tag tako-server:local") {
		t.Errorf("images of the first try must not replace the kept previous ones:\n%s", calls)
	}
	exit, st, calls = rig(t).run("FAKE_BAD=console")
	if exit != 1 || st["state"] != "rolled_back" || !strings.Contains(st["message"], "restored oldoldold") || !strings.Contains(calls, "git reset oldoldold") {
		t.Errorf("exit %d %v\n%s", exit, st, calls)
	}

	// Without a note of what runs, or without kept images, nothing is taken for granted.
	r := newOTARig(t)
	must(t, os.WriteFile(filepath.Join(r.dir, "fake", "head"), []byte("newnewnew\n"), 0o644))
	if exit, st, calls := r.run(); exit != 0 || !strings.Contains(calls, "compose build") || !strings.Contains(calls, "tag tako-server:local tako-server:rollback") {
		t.Errorf("exit %d %v\n%s", exit, st, calls)
	}
}

// Regression test for #266: a long build looked the same as a dead node.
func TestOTAScriptShowsProgressDuringABuild(t *testing.T) {
	r := newOTARig(t)
	exit, st, calls := r.run("FAKE_SLOW_BUILD=1", "OTA_PROGRESS_SECONDS=1")
	if exit != 0 || st["state"] != "done" {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}
	var before, during map[string]string
	must(t, json.Unmarshal([]byte(r.file("fake/before")), &before))
	must(t, json.Unmarshal([]byte(r.file("fake/during")), &during))
	if before["time"] == "" || during["time"] <= before["time"] || during["state"] != "building" || during["message"] != before["message"] {
		t.Errorf("before %v, during %v", before, during)
	}
}

func TestOTAScriptBuildFailureTouchesNothing(t *testing.T) {
	r := newOTARig(t)
	exit, st, calls := r.run("FAKE_BUILD_FAIL=1")
	if exit != 1 || st["state"] != "failed" || !strings.Contains(st["message"], "nothing was restarted") {
		t.Fatalf("exit %d %v", exit, st)
	}
	if strings.Contains(calls, "compose up") || !strings.Contains(calls, "git reset oldoldold") || !strings.Contains(calls, "tag tako-server:rollback tako-server:local") {
		t.Fatalf("a failed build must not recreate anything and must restore the checkout and the images:\n%s", calls)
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

// #264: a rollback that did not bring the previous build back must not read as rolled_back.
func TestOTAScriptRollbackIsVerified(t *testing.T) {
	rigs := map[string]struct {
		rig func(*testing.T) *otaRig
		env []string
	}{
		"nightly":           {newOTARig, nil},
		"stable":            {stableRig, []string{"TAG=v0.3.1", "FAKE_PREV_TAG=v0.3.0"}},
		"stable to nightly": {stableRig, []string{"SWITCH=1", "FAKE_PREV_TAG=v0.3.0"}},
		"nightly to stable": {nightlyComposeRig, []string{"SWITCH=1", "TAG=v0.3.1"}},
	}
	for name, c := range rigs {
		for env, want := range map[string]string{
			"FAKE_RESTORED_DOWN=console": "console is not running",
			"FAKE_RESTORED_LOOPS=server": "server keeps restarting",
			"FAKE_RESTORED_UNHEALTHY=1":  "does not answer its health check",
			"FAKE_WRONG_IMAGE=console":   "console does not run its previous image",
		} {
			t.Run(name+"/"+env, func(t *testing.T) {
				exit, st, calls := c.rig(t).run(append([]string{"FAKE_BAD=console", env}, c.env...)...)
				if exit != 2 || st["state"] != "failed" || !strings.Contains(st["message"], want) {
					t.Errorf("exit %d %v\n%s", exit, st, calls)
				}
			})
		}
	}
}

// #264: without the previous image there is nothing to go back to, and the script has to say so.
func TestOTAScriptMissingRollbackImageIsLoud(t *testing.T) {
	for name, c := range map[string]struct {
		rig func(*testing.T) *otaRig
		env []string
	}{
		"nightly":           {newOTARig, nil},
		"nightly to stable": {nightlyComposeRig, []string{"SWITCH=1", "TAG=v0.3.1"}},
	} {
		t.Run(name+"/cannot be kept", func(t *testing.T) {
			exit, st, calls := c.rig(t).run(append([]string{"FAKE_TAG_FAIL=tako-console:local"}, c.env...)...)
			if exit != 1 || st["state"] != "failed" || !strings.Contains(st["message"], "nothing was restarted") || strings.Contains(calls, "compose") {
				t.Errorf("exit %d %v\n%s", exit, st, calls)
			}
		})
		t.Run(name+"/gone when needed", func(t *testing.T) {
			exit, st, calls := c.rig(t).run(append([]string{"FAKE_BAD=console", "FAKE_TAG_FAIL=tako-console:rollback"}, c.env...)...)
			if exit != 2 || st["state"] != "failed" || !strings.Contains(st["message"], "image of console is gone") || strings.Contains(calls, "--no-deps server console agent") {
				t.Errorf("exit %d %v\n%s", exit, st, calls)
			}
		})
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
	if slices.Contains(env, "TEST_NEW_NAME=1") {
		must(t, os.Rename(filepath.Join(r.dir, "docker-compose.yml"), filepath.Join(r.dir, "compose.yaml")))
	}
	bin := filepath.Join(r.dir, "bin")
	must(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(preflightDocker), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n[ -n \"$FAKE_NO_ORIGIN\" ] && exit 2; exit 0\n"), 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "df"), []byte("#!/bin/sh\necho Filesystem\necho x 1 1 ${FAKE_FREE_KB:-9999999} 1% /\n"), 0o755))
	for _, e := range env {
		if e == "TEST_STABLE=1" { // a node installed from release images: no checkout, a recorded channel
			must(t, os.RemoveAll(filepath.Join(r.dir, "src")))
			must(t, os.WriteFile(filepath.Join(r.dir, "channel"), []byte("channel=stable\nversion=v0.3.0\n"), 0o644))
			must(t, os.WriteFile(filepath.Join(bin, "curl"), []byte("#!/bin/sh\n[ -n \"$FAKE_NO_REGISTRY\" ] && exit 6; exit 0\n"), 0o755))
		}
	}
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
		{"new name of the compose file", "ok", []string{"TEST_NEW_NAME=1"}, 0},
		{"docker daemon down", "docker daemon does not answer", []string{"FAKE_NO_DAEMON=1"}, 1},
		{"origin unreachable", "cannot reach origin", []string{"FAKE_NO_ORIGIN=1"}, 1},
		{"disk nearly full", "MB free", []string{"FAKE_FREE_KB=500000"}, 1},
		{"build cache unreadable", "cache looks unhealthy", []string{"FAKE_BAD_CACHE=1"}, 1},
		{"stable node needs no checkout", "ok", []string{"TEST_STABLE=1"}, 0},
		{"stable node cannot reach the registry", "cannot reach ghcr.io", []string{"TEST_STABLE=1", "FAKE_NO_REGISTRY=1"}, 1},
		{"stable node ignores an unreachable origin", "ok", []string{"TEST_STABLE=1", "FAKE_NO_ORIGIN=1"}, 0},
		{"stable node moving to nightly checks the repository", "ok", []string{"TEST_STABLE=1", "WANT=nightly"}, 0},
		{"stable node moving to nightly cannot reach the repository", "cannot reach the Tako repository", []string{"TEST_STABLE=1", "WANT=nightly", "FAKE_NO_ORIGIN=1"}, 1},
		{"nightly node moving to stable checks the registry", "ok", []string{"WANT=stable", "FAKE_NO_ORIGIN=1"}, 0},
	}
	for _, c := range cases {
		exit, out := runPreflight(t, c.env...)
		if exit != c.exit || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, out %q, want %q", c.name, exit, out, c.want)
		}
	}
}

const stableCompose = `services:
  server:
    image: ghcr.io/gettako/tako-server:v0.3.0
  console:
    image: ghcr.io/gettako/tako-console:v0.3.0
  traefik:
    image: traefik:v3.8.3
  agent:
    image: ghcr.io/gettako/tako-agent:v0.3.0
`

// stableRig is a node installed from release images: no checkout, a recorded release, image lines.
func stableRig(t *testing.T) *otaRig {
	r := newOTARig(t)
	must(t, os.RemoveAll(filepath.Join(r.dir, "src")))
	must(t, os.WriteFile(filepath.Join(r.dir, "channel"), []byte("channel=stable\nversion=v0.3.0\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(r.dir, "docker-compose.yml"), []byte(stableCompose), 0o644))
	return r
}

func (r *otaRig) file(name string) string {
	b, _ := os.ReadFile(filepath.Join(r.dir, name))
	return string(b)
}

func TestOTAScriptStablePullsTheReleaseAndRecreatesInOrder(t *testing.T) {
	r := stableRig(t)
	exit, st, calls := r.run("TAG=v0.3.1", "FAKE_PREV_TAG=v0.3.0")
	if exit != 0 || st["state"] != "done" || st["from"] != "v0.3.0" || st["target"] != "newnewnew" {
		t.Fatalf("exit %d status %v\n%s", exit, st, calls)
	}
	if strings.Contains(calls, "compose build") || strings.Contains(calls, "git ") {
		t.Fatalf("a stable node must not build or touch git:\n%s", calls)
	}
	pull := strings.LastIndex(calls, "docker pull")
	s, c, a := strings.Index(calls, "--no-deps server"), strings.Index(calls, "--no-deps console"), strings.Index(calls, "--no-deps agent")
	if !(pull >= 0 && pull < s && s < c && c < a) {
		t.Fatalf("every image is pulled before anything is recreated, then server, console, agent:\n%s", calls)
	}
	for _, img := range []string{"ghcr.io/gettako/tako-server:v0.3.1", "ghcr.io/gettako/tako-console:v0.3.1", "ghcr.io/gettako/tako-agent:v0.3.1"} {
		if !strings.Contains(r.file("docker-compose.yml"), "image: "+img) || !strings.Contains(calls, "docker pull "+img) {
			t.Fatalf("%s missing from the compose file or the pulls:\n%s", img, r.file("docker-compose.yml"))
		}
	}
	if !strings.Contains(r.file("docker-compose.yml"), "image: traefik:v3.8.3") {
		t.Fatal("the update must leave Traefik's pin alone")
	}
	if got := r.file("channel"); got != "channel=stable\nversion=v0.3.1\n" {
		t.Fatalf("channel file = %q", got)
	}
}

func TestOTAScriptStablePullFailureTouchesNothing(t *testing.T) {
	r := stableRig(t)
	exit, st, calls := r.run("TAG=v0.3.1", "FAKE_PULL_FAIL=1")
	if exit != 1 || st["state"] != "failed" || !strings.Contains(st["message"], "nothing was restarted") {
		t.Fatalf("exit %d %v", exit, st)
	}
	if strings.Contains(calls, "compose up") || r.file("docker-compose.yml") != stableCompose || !strings.Contains(r.file("channel"), "v0.3.0") {
		t.Fatalf("a failed pull must change nothing:\n%s\n%s", calls, r.file("docker-compose.yml"))
	}
}

func TestOTAScriptStableRollsBackToThePreviousRelease(t *testing.T) {
	r := stableRig(t)
	exit, st, calls := r.run("TAG=v0.3.1", "FAKE_PREV_TAG=v0.3.0", "FAKE_BAD=console")
	if exit != 1 || st["state"] != "rolled_back" || !strings.Contains(st["message"], "console") {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}
	if r.file("docker-compose.yml") != stableCompose || !strings.Contains(r.file("channel"), "version=v0.3.0") {
		t.Fatalf("rollback must restore the compose file and keep the old release recorded:\n%s\n%s", r.file("docker-compose.yml"), r.file("channel"))
	}
	if strings.Contains(calls, "--no-deps agent") && strings.Index(calls, "--no-deps agent") < strings.LastIndex(calls, "up -d --no-build --no-deps server console agent") {
		t.Fatalf("agent must not be recreated before the rollback after console failed:\n%s", calls)
	}
}

func TestOTAScriptStableAlreadyCurrent(t *testing.T) {
	r := stableRig(t)
	r.agentRuns("newnewnew")
	exit, st, calls := r.run("TAG=v0.3.0")
	if exit != 0 || st["state"] != "done" || strings.Contains(calls, "pull") || strings.Contains(calls, "compose") {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}

	// #265: the recorded release alone does not prove that the containers run it.
	r = stableRig(t)
	r.agentRuns("oldoldold")
	if exit, st, calls := r.run("TAG=v0.3.0"); exit != 0 || st["state"] != "done" || !strings.Contains(calls, "--no-deps agent") {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}
}

func TestOTAScriptRefusesAnUpdateForTheOtherChannel(t *testing.T) {
	stable := stableRig(t)
	if exit, st, _ := stable.run(); exit != 1 || st["state"] != "failed" || !strings.Contains(st["message"], "stable channel but the update is for nightly") {
		t.Fatalf("a stable node given a commit: exit %d %v", exit, st)
	}
	nightly := newOTARig(t)
	if exit, st, calls := nightly.run("TAG=v0.3.1"); exit != 1 || st["state"] != "failed" || !strings.Contains(st["message"], "nightly channel but the update is for stable") || strings.Contains(calls, "pull") {
		t.Fatalf("a nightly node given a release: exit %d %v\n%s", exit, st, calls)
	}
}

const nightlyCompose = `services:
  server:
    build:
      context: SRC
      dockerfile: server/Dockerfile
    image: tako-server:local
    container_name: tako-server
  console:
    build:
      context: SRC/console
      dockerfile: Dockerfile
    image: tako-console:local
  agent:
    build:
      context: SRC
      dockerfile: agent/Dockerfile
    image: tako-agent:local
  traefik:
    image: traefik:v3.8.3
`

// nightlyComposeRig is a nightly node: a checkout, a compose file that builds from it.
func nightlyComposeRig(t *testing.T) *otaRig {
	r := newOTARig(t)
	must(t, os.WriteFile(filepath.Join(r.dir, "channel"), []byte("channel=nightly\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(r.dir, "docker-compose.yml"), []byte(strings.ReplaceAll(nightlyCompose, "SRC", filepath.Join(r.dir, "src"))), 0o644))
	return r
}

func TestOTAScriptSwitchStableToNightlyClonesBuildsAndRewritesTheCompose(t *testing.T) {
	r := stableRig(t)
	exit, st, calls := r.run("SWITCH=1", "FAKE_PREV_TAG=v0.3.0")
	if exit != 0 || st["state"] != "done" || st["from"] != "v0.3.0" || !strings.Contains(st["message"], "nightly") {
		t.Fatalf("exit %d status %v\n%s", exit, st, calls)
	}
	clone, build := strings.Index(calls, "git clone"), strings.Index(calls, "compose build")
	s, c, a := strings.Index(calls, "--no-deps server"), strings.Index(calls, "--no-deps console"), strings.Index(calls, "--no-deps agent")
	if !(clone >= 0 && clone < build && build < s && s < c && c < a) || strings.Contains(calls, ":v0.3") {
		t.Fatalf("clone, build everything, then recreate in order, without a release:\n%s", calls)
	}
	if !strings.Contains(calls, "TAKO_COMMIT=newnewnew") || !strings.Contains(calls, "TAKO_CHANNEL=nightly") {
		t.Fatalf("the build must carry the nightly identity:\n%s", calls)
	}
	src, got := filepath.Join(r.dir, "src"), r.file("docker-compose.yml")
	for _, block := range []string{
		"    build:\n      context: " + src + "\n      dockerfile: server/Dockerfile\n    image: tako-server:local\n",
		"    build:\n      context: " + src + "/console\n      dockerfile: Dockerfile\n    image: tako-console:local\n",
		"    image: traefik:v3.8.3",
	} {
		if !strings.Contains(got, block) {
			t.Fatalf("missing %q in:\n%s", block, got)
		}
	}
	if strings.Contains(got, "ghcr.io") {
		t.Fatalf("no release image may be left behind:\n%s", got)
	}
	if got := r.file("channel"); got != "channel=nightly\n" {
		t.Fatalf("channel file = %q", got)
	}
}

func TestOTAScriptSwitchNightlyToStablePullsAndRewritesTheCompose(t *testing.T) {
	r := nightlyComposeRig(t)
	exit, st, calls := r.run("SWITCH=1", "TAG=v0.3.1")
	if exit != 0 || st["state"] != "done" || st["from"] != "oldoldold" {
		t.Fatalf("exit %d status %v\n%s", exit, st, calls)
	}
	pull, s := strings.LastIndex(calls, "docker pull"), strings.Index(calls, "--no-deps server")
	if pull < 0 || pull > s || strings.Contains(calls, "compose build") || !strings.Contains(calls, "tag tako-server:local tako-server:rollback") {
		t.Fatalf("pull every image, keep the running ones for the way back, never build:\n%s", calls)
	}
	got := r.file("docker-compose.yml")
	for _, img := range []string{"ghcr.io/gettako/tako-server:v0.3.1", "ghcr.io/gettako/tako-console:v0.3.1", "ghcr.io/gettako/tako-agent:v0.3.1", "traefik:v3.8.3"} {
		if !strings.Contains(got, "image: "+img) {
			t.Fatalf("%s missing:\n%s", img, got)
		}
	}
	if strings.Contains(got, "build:") || strings.Contains(got, "context:") || strings.Contains(got, "dockerfile:") || strings.Contains(got, ":local") {
		t.Fatalf("no source build may be left behind:\n%s", got)
	}
	if got := r.file("channel"); got != "channel=stable\nversion=v0.3.1\n" {
		t.Fatalf("channel file = %q", got)
	}
}

func TestOTAScriptSwitchRollsBackTheComposeAndKeepsTheChannel(t *testing.T) {
	r := stableRig(t)
	exit, st, calls := r.run("SWITCH=1", "FAKE_PREV_TAG=v0.3.0", "FAKE_NO_ROLLBACK_IMAGE=1", "FAKE_BAD=console")
	if exit != 1 || st["state"] != "rolled_back" || r.file("docker-compose.yml") != stableCompose || !strings.Contains(r.file("channel"), "channel=stable") {
		t.Fatalf("a failed stable to nightly switch must leave the node on stable: exit %d %v\n%s\n%s", exit, st, calls, r.file("channel"))
	}
	n := nightlyComposeRig(t)
	exit, st, calls = n.run("SWITCH=1", "TAG=v0.3.1", "FAKE_BAD=console")
	if exit != 1 || st["state"] != "rolled_back" || strings.ReplaceAll(n.file("docker-compose.yml"), logLimit, "") != strings.ReplaceAll(nightlyCompose, "SRC", filepath.Join(n.dir, "src")) || n.file("channel") != "channel=nightly\n" {
		t.Fatalf("a failed nightly to stable switch must leave the node on nightly: exit %d %v\n%s\n%s", exit, st, calls, n.file("docker-compose.yml"))
	}
}

func TestOTAScriptSwitchFailsBeforeTouchingAnything(t *testing.T) {
	for name, env := range map[string][]string{"clone": {"FAKE_CLONE_FAIL=1"}, "build": {"FAKE_BUILD_FAIL=1"}} {
		r := stableRig(t)
		exit, st, calls := r.run(append([]string{"SWITCH=1"}, env...)...)
		if exit != 1 || st["state"] != "failed" || strings.Contains(calls, "compose up") || r.file("docker-compose.yml") != stableCompose || !strings.Contains(r.file("channel"), "channel=stable") {
			t.Fatalf("%s failure: exit %d %v\n%s", name, exit, st, calls)
		}
	}
	n := nightlyComposeRig(t)
	exit, st, calls := n.run("SWITCH=1", "TAG=v0.3.1", "FAKE_PULL_FAIL=1")
	if exit != 1 || st["state"] != "failed" || strings.Contains(calls, "compose up") || n.file("channel") != "channel=nightly\n" {
		t.Fatalf("pull failure: exit %d %v\n%s", exit, st, calls)
	}
}

func TestOTAScriptSwitchWithoutTheFlagIsRefused(t *testing.T) {
	r := nightlyComposeRig(t)
	if exit, st, calls := r.run("TAG=v0.3.1"); exit != 1 || st["state"] != "failed" || strings.Contains(calls, "pull") || r.file("channel") != "channel=nightly\n" {
		t.Fatalf("exit %d %v\n%s", exit, st, calls)
	}
}

func TestParseOTATarget(t *testing.T) {
	for target, want := range map[string][3]string{
		"43ddb30aa11b":                   {"", "43ddb30aa11b", ""},
		"v0.3.1@43ddb30aa11b":            {"v0.3.1", "43ddb30aa11b", ""},
		"v1.0.0-rc.1@43ddb30aa11b0000aa": {"v1.0.0-rc.1", "43ddb30aa11b0000aa", ""},
		"switch:v0.3.1@43ddb30aa11b":     {"v0.3.1", "43ddb30aa11b", "yes"},
		"switch:43ddb30aa11b":            {"", "43ddb30aa11b", "yes"},
	} {
		tag, commit, switching, err := parseOTATarget(target)
		if err != nil || tag != want[0] || commit != want[1] || switching != (want[2] != "") {
			t.Errorf("%q -> %q %q %v %v", target, tag, commit, switching, err)
		}
	}
	for _, bad := range []string{"", "latest@43ddb30", "v0.3.1@", "v0.3.1@zzz", "v0.3.1;rm@43ddb30", "43ddb30; reboot", "@43ddb30", "switch:", "switch:switch:43ddb30"} {
		if _, _, _, err := parseOTATarget(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	cmd, err := otaCommand("v0.3.1@43ddb30aa11b", false)
	if err != nil || !strings.Contains(cmd, "TARGET=43ddb30aa11b TAG=v0.3.1 SWITCH= ") {
		t.Fatalf("command = %q (%v)", cmd, err)
	}
	cmd, err = otaCommand("switch:43ddb30aa11b", false)
	if err != nil || !strings.Contains(cmd, "TAG= SWITCH=1 ") {
		t.Fatalf("a switch must reach the script as SWITCH=1: %q (%v)", cmd, err)
	}
	if _, err := preflightCommand("nightly"); err != nil {
		t.Fatal(err)
	}
	if _, err := preflightCommand("x; reboot"); err == nil {
		t.Fatal("a channel is stable or nightly, nothing else")
	}
}

const logLimit = "    logging: {driver: json-file, options: {max-size: 10m, max-file: \"3\"}}\n"

func TestOTAScriptLimitsTheLogsOfTako(t *testing.T) {
	r := stableRig(t)
	const agent, other = "    container_name: tako-agent\n", "  own:\n    image: a\n    container_name: own\n"
	must(t, os.WriteFile(filepath.Join(r.dir, "docker-compose.yml"), []byte(stableCompose+agent+other), 0o600))
	for _, tag := range []string{"v0.3.1", "v0.3.2"} { // the second finds the limit there
		if exit, st, calls := r.run("TAG="+tag, "FAKE_PREV_TAG=v0.3.0"); exit != 0 {
			t.Fatalf("exit %d status %v\n%s", exit, st, calls)
		}
		if got := r.file("docker-compose.yml"); !strings.HasSuffix(got, agent+logLimit+other) || strings.Count(got, "logging") != 1 {
			t.Fatalf("%s:\n%s", tag, got)
		}
	}
}
