package fugu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/traefik"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
)

func TestTheLogStaysUntilTheMasterHasIt(t *testing.T) {
	m := New(nil, nil, t.TempDir(), t.TempDir())
	for i := range 3 {
		m.log.push(logLine{fmt.Sprintf("2026-01-01T00:00:0%dZ", i), fmt.Sprintf("{%d}", i)})
	}
	if got := m.Lines(); len(got) != 3 {
		t.Fatalf("%d lines", len(got))
	}
	// The master did not answer, and another line came.
	m.log.push(logLine{"2026-01-01T00:00:03Z", "{3}"})
	if got := m.Lines(); len(got) != 4 || string(got[0]) != "{0}" {
		t.Fatalf("got %s", got)
	}
	m.log.push(logLine{"2026-01-01T00:00:04Z", "{4}"})
	m.Stored()
	if got := m.Lines(); len(got) != 1 || string(got[0]) != "{4}" {
		t.Fatalf("a line that was not sent is gone: %s", got)
	}
	again := New(nil, nil, m.stateDir, t.TempDir())
	if from, _ := again.log.position(); from != "2026-01-01T00:00:03Z" {
		t.Errorf("a new agent reads on from %q", from)
	}
}

func TestABatchFitsAMessageAndAFullQueueWaits(t *testing.T) {
	m := New(nil, nil, t.TempDir(), t.TempDir())
	line := strings.Repeat("x", 200<<10)
	n := 0
	for m.log.push(logLine{fmt.Sprint(n), line}) {
		n++
	}
	if n != maxQueue/len(line) {
		t.Errorf("the queue took %d lines", n)
	}
	if got := len(m.Lines()); got != maxBatch/len(line) {
		t.Errorf("a batch has %d lines", got)
	}
	m.Stored()
	if !m.log.push(logLine{"next", line}) {
		t.Error("there is no room after the master stored a batch")
	}
}

func TestEveryEngineFileHasAPlace(t *testing.T) {
	files, err := engineFiles.ReadDir("crowdsec")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if enginePaths[f.Name()] == "" {
			t.Errorf("%s is not copied into the container", f.Name())
		}
	}
	if len(files) != len(enginePaths) {
		t.Errorf("%d files for %d places", len(files), len(enginePaths))
	}
	if _, err := engineTar(); err != nil {
		t.Error(err)
	}
}

func TestStatus(t *testing.T) {
	c := func(name, state string) types.Container {
		return types.Container{Names: []string{"/" + name}, State: state}
	}
	for want, all := range map[string][]types.Container{
		"":                        {c("tako-agent", "running")},
		"running":                 {c(proxyName, "running"), c(engineName, "running")},
		"fugu is not running":     {c(proxyName, "restarting"), c(engineName, "running")},
		"crowdsec is not running": {c(proxyName, "running")},
	} {
		if got := Status(all); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestWhenToLookForNewRules(t *testing.T) {
	now := time.Now()
	for name, c := range map[string]struct {
		rules Rules
		want  bool
	}{
		"never":                   {Rules{}, true},
		"a new container":         {Rules{Engine: "old", CheckedAt: now, TriedAt: now}, true},
		"an hour ago":             {Rules{Engine: "e", CheckedAt: now.Add(-time.Hour), TriedAt: now.Add(-time.Hour)}, false},
		"yesterday":               {Rules{Engine: "e", CheckedAt: now.Add(-25 * time.Hour), TriedAt: now.Add(-25 * time.Hour)}, true},
		"it failed a minute ago":  {Rules{Engine: "e", CheckedAt: now.Add(-25 * time.Hour), TriedAt: now.Add(-time.Minute)}, false},
		"it failed two hours ago": {Rules{Engine: "e", TriedAt: now.Add(-2 * time.Hour)}, true},
	} {
		if got := c.rules.due("e", now); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// run is what docker.Client.Exec does.
func run(ctx context.Context, cli *client.Client, name, cmd string) (string, int, error) {
	made, err := cli.ContainerExecCreate(ctx, name, container.ExecOptions{Cmd: []string{"sh", "-c", cmd}, AttachStdout: true, AttachStderr: true})
	if err != nil {
		return "", 0, err
	}
	conn, err := cli.ContainerExecAttach(ctx, made.ID, container.ExecAttachOptions{})
	if err != nil {
		return "", 0, err
	}
	defer conn.Close()
	var out strings.Builder
	if _, err := stdcopy.StdCopy(&out, &out, conn.Reader); err != nil {
		return "", 0, err
	}
	info, err := cli.ContainerExecInspect(ctx, made.ID)
	return out.String(), info.ExitCode, err
}

// Runs the real images: TAKO_FUGU_TEST_IMAGE and TAKO_FUGU_TEST_ENGINE_IMAGE. With
// TAKO_FUGU_TEST_OLD_ENGINE_IMAGE it also updates CrowdSec from that version, v1.8.3 or newer.
func TestWithDocker(t *testing.T) {
	img, engine := os.Getenv("TAKO_FUGU_TEST_IMAGE"), os.Getenv("TAKO_FUGU_TEST_ENGINE_IMAGE")
	if img == "" || engine == "" {
		t.Skip("no images given")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{proxyName, engineName} {
		if _, err := cli.ContainerInspect(ctx, name); !client.IsErrNotFound(err) {
			t.Fatalf("%s exists on this machine", name)
		}
	}
	if _, err := cli.NetworkInspect(ctx, networkName, network.InspectOptions{}); client.IsErrNotFound(err) {
		if _, err := cli.NetworkCreate(ctx, networkName, network.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cli.NetworkRemove(context.Background(), networkName) })
	}
	dynamic := t.TempDir()
	exec := func(ctx context.Context, name, cmd string) (string, int, error) { return run(ctx, cli, name, cmd) }
	m := New(cli, exec, filepath.Join(t.TempDir(), "fugu"), dynamic)
	t.Cleanup(func() {
		for _, name := range []string{proxyName, engineName, nextEngine, formerEngine} {
			_ = cli.ContainerRemove(context.Background(), name, container.RemoveOptions{Force: true, RemoveVolumes: true})
		}
		_ = cli.VolumeRemove(context.Background(), proxyVolume, true)
		_ = cli.VolumeRemove(context.Background(), engineVolume, true)
	})
	go m.FollowLog(ctx)

	req := func(revision uint64, mode string) Request {
		return Request{Image: img, EngineImage: engine, Revision: revision, Protection: traefik.Protection{"shop": false},
			Policy: json.RawMessage(fmt.Sprintf(`{"revision":%d,"services":{"shop":{"mode":"%s"}}}`, revision, mode))}
	}
	handle := func(r Request) (string, error) {
		raw, _ := json.Marshal(r)
		return m.Handle(ctx, string(raw))
	}
	id := func(name string) string {
		t.Helper()
		info, err := cli.ContainerInspect(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return info.ID + info.State.StartedAt
	}
	// Fugu answers an attack itself in block mode. Otherwise it tries the backend, which is not there.
	attack := func() int {
		t.Helper()
		info, err := cli.ContainerInspect(ctx, proxyName)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := http.NewRequest("GET", "http://"+address(info)+":8480/.env", nil)
		r.Header.Set("X-Fugu-Service", "shop")
		r.Header.Set("X-Fugu-Backend", "http://127.0.0.1:1")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		return res.StatusCode
	}

	if err := traefik.WriteDynamicConfig(dynamic, traefik.RouteConfig{ServiceName: "shop", ContainerNames: []string{"shop"}, TargetPort: 80, Domains: []string{"shop.test"}}); err != nil {
		t.Fatal(err)
	}
	const missing = "docker.io/crowdsecurity/crowdsec:v0.0.0-not-there"
	noEngine, noProxy := req(1, "monitor"), req(1, "monitor")
	noEngine.EngineImage, noProxy.Image = missing, missing
	for _, r := range []Request{noEngine, noProxy} {
		if _, err := handle(r); err == nil || !strings.Contains(err.Error(), "could not download "+missing) {
			t.Errorf("an image that is not there: %v", err)
		}
		for _, name := range []string{proxyName, engineName} {
			if _, err := cli.ContainerInspect(ctx, name); !client.IsErrNotFound(err) {
				t.Errorf("%s was installed without the other: %v", name, err)
			}
		}
	}
	if _, ok, err := m.last(); ok || err != nil {
		t.Errorf("a failed installation counts as installed: %v", err)
	}
	if old := os.Getenv("TAKO_FUGU_TEST_OLD_ENGINE_IMAGE"); old != "" {
		r := req(1, "block")
		r.EngineImage = old
		if _, err := handle(r); err != nil {
			t.Fatalf("the old version: %v", err)
		}
		before := id(engineName)
		if got := attack(); got != http.StatusForbidden {
			t.Errorf("the old version answers %d", got)
		}
		r.EngineImage = missing
		if _, err := handle(r); err == nil || id(engineName) != before {
			t.Errorf("a failed update touched what works: %v", err)
		}
		if _, err := handle(req(1, "block")); err != nil {
			t.Fatalf("the update: %v", err)
		}
		if id(engineName) == before {
			t.Error("the old version still runs")
		}
		if got := attack(); got != http.StatusForbidden {
			t.Errorf("after the update it answers %d", got)
		}
	}
	out, err := handle(req(1, "monitor"))
	if err != nil || out != `{"stale":["shop"]}` {
		t.Fatalf("install: %q %v", out, err)
	}
	if got := attack(); got != http.StatusBadGateway {
		t.Errorf("monitor answers %d", got)
	}
	proxy, eng := id(proxyName), id(engineName)
	if _, err := handle(req(2, "block")); err != nil {
		t.Fatal(err)
	}
	if got := attack(); got != http.StatusForbidden {
		t.Errorf("block answers %d", got)
	}
	bad := req(3, "nonsense")
	if _, err := handle(bad); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("a wrong policy: %v", err)
	}
	if got := attack(); got != http.StatusForbidden {
		t.Errorf("after a refused policy it answers %d", got)
	}
	if id(proxyName) != proxy || id(engineName) != eng {
		t.Error("a new policy restarted a container")
	}
	expect := func(want ...string) {
		t.Helper()
		log := ""
		for range 50 {
			for _, l := range m.Lines() {
				log += string(l) + "\n"
			}
			m.Stored()
			if !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(log, w) }) {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Errorf("want %q, the log has:\n%s", want, log)
	}
	expect("would_block", `"action":"blocked"`, "vpatch-env-access", "policy_refused")

	// Another engine takes over without a request that nobody checked.
	profile := func(revision uint64, name string) Request {
		r := req(revision, "block")
		r.Strict = name == "strict"
		r.Policy = json.RawMessage(fmt.Sprintf(`{"revision":%d,"services":{"shop":{"mode":"block","profile":"%s"}}}`, revision, name))
		return r
	}
	for i, name := range []string{"strict", "standard"} {
		eng = id(engineName)
		stop, counted := make(chan struct{}), make(chan [2]int)
		go func() {
			var n [2]int
			for {
				select {
				case <-stop:
					counted <- n
					return
				case <-time.After(10 * time.Millisecond):
					if n[0]++; attack() != http.StatusForbidden {
						n[1]++
					}
				}
			}
		}()
		begin := time.Now()
		_, err := handle(profile(uint64(4+i), name))
		took := time.Since(begin)
		time.Sleep(time.Second)
		close(stop)
		n := <-counted
		t.Logf("to %s in %v: %d of %d attacks passed", name, took, n[1], n[0])
		if err != nil || n[1] > 0 {
			t.Errorf("to %s: %d of %d attacks passed, %v", name, n[1], n[0], err)
		}
		if id(engineName) == eng {
			t.Errorf("to %s: the engine is the old one", name)
		}
		if r := m.Rules(); r.Error != "" || !strings.HasPrefix(id(engineName), r.Engine) || r.Engine == "" {
			t.Errorf("to %s: the new engine began without the newest rules: %+v", name, r)
		}
	}
	proxy, eng = id(proxyName), id(engineName)
	// It must also start again with the policy that was put back.
	if err := cli.ContainerRemove(ctx, proxyName, container.RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := handle(req(2, "block")); err != nil {
		t.Fatalf("healing: %v", err)
	}
	if got := attack(); got != http.StatusForbidden {
		t.Errorf("after healing it answers %d", got)
	}
	expect(`"action":"blocked"`)

	// Without one that starts, the old engine goes on.
	eng = id(engineName)
	m.exec = func(context.Context, string, string) (string, int, error) {
		return "", 0, cli.ContainerKill(ctx, nextEngine, "KILL")
	}
	if _, err := handle(profile(6, "strict")); err == nil || id(engineName) != eng {
		t.Errorf("an engine that does not start: %v", err)
	}
	m.exec = exec
	for _, name := range []string{nextEngine, formerEngine} {
		if _, err := cli.ContainerInspect(ctx, name); !client.IsErrNotFound(err) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
	if got := attack(); got != http.StatusForbidden {
		t.Errorf("after an engine that does not start it answers %d", got)
	}

	for name, limit := range map[string]int64{proxyName: proxyMemory, engineName: engineMemory} {
		info, err := cli.ContainerInspect(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if info.HostConfig.Memory != limit<<20 || !slices.Contains(info.HostConfig.CapDrop, "ALL") {
			t.Errorf("%s runs with %d bytes and without %v", name, info.HostConfig.Memory, info.HostConfig.CapDrop)
		}
	}

	// Without the master.
	if err := cli.ContainerRemove(ctx, engineName, container.RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if err := cli.ContainerStop(ctx, proxyName, container.StopOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := m.Repair(ctx); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if got := attack(); got != http.StatusForbidden {
		t.Errorf("after the repair it answers %d", got)
	}

	proxy, eng = id(proxyName), id(engineName)
	spoil := func(ctx context.Context, name, cmd string) (string, int, error) {
		return run(ctx, cli, name, strings.Replace(cmd, "timeout 60 cscli hub update && timeout 300 cscli hub upgrade",
			`echo "downloading a rule" && echo "rules: [ {" >> $(readlink -f $(ls /etc/crowdsec/appsec-rules/*.yaml | head -n 1))`, 1))
	}
	m.exec = spoil
	m.rules.Store(&Rules{}) // the engine looked for them before it took over
	if err := m.UpdateRules(ctx); err == nil || !strings.Contains(err.Error(), "do not load") {
		t.Errorf("broken rules: %v", err)
	}
	if id(engineName) != eng {
		t.Error("the engine started again for rules that do not load")
	}
	if err := cli.ContainerRestart(ctx, engineName, container.StopOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := m.engineReady(ctx, engineName, false); err != nil {
		t.Errorf("the old rules are not back: %v", err)
	}
	if got := attack(); got != http.StatusForbidden {
		t.Errorf("after a restart it answers %d", got)
	}
	if r := New(cli, exec, m.stateDir, dynamic).Rules(); r.Error == "" || !r.CheckedAt.IsZero() {
		t.Errorf("a new agent knows %+v", r)
	}
	m.exec = exec
	m.rules.Store(&Rules{})
	if err := m.UpdateRules(ctx); err != nil {
		t.Errorf("new rules: %v", err)
	}
	if r := m.Rules(); r.Error != "" || time.Since(r.CheckedAt) > time.Minute*5 {
		t.Errorf("after new rules: %+v", r)
	}
	if got := attack(); got != http.StatusForbidden {
		t.Errorf("after new rules it answers %d", got)
	}
	if err := m.Repair(ctx); err != nil || id(proxyName) != proxy {
		t.Errorf("a repair touched what works: %v", err)
	}

	if _, err := handle(Request{Remove: true}); err != nil {
		t.Fatalf("no route goes through Fugu, but: %v", err)
	}
	for _, name := range []string{proxyName, engineName} {
		if _, err := cli.ContainerInspect(ctx, name); !client.IsErrNotFound(err) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
	if err := m.Repair(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ContainerInspect(ctx, proxyName); !client.IsErrNotFound(err) {
		t.Error("the repair installed what was removed")
	}
	// What was kept has to work with a new installation.
	if _, err := handle(req(2, "block")); err != nil {
		t.Fatalf("installed again: %v", err)
	}
	if got := attack(); got != http.StatusForbidden {
		t.Errorf("installed again it answers %d", got)
	}
	// Only tags of its own, so that the images stay for the next run of this test.
	purge := Request{Remove: true, Purge: true, Image: "fugu-purge-test:1", EngineImage: "fugu-purge-test:2"}
	if err := errors.Join(cli.ImageTag(ctx, img, purge.Image), cli.ImageTag(ctx, engine, purge.EngineImage)); err != nil {
		t.Fatal(err)
	}
	if _, err := handle(purge); err != nil {
		t.Fatalf("purge: %v", err)
	}
	for _, name := range []string{proxyVolume, engineVolume} {
		if _, err := cli.VolumeInspect(ctx, name); !client.IsErrNotFound(err) {
			t.Errorf("volume %s is still there: %v", name, err)
		}
	}
	for _, ref := range []string{purge.Image, purge.EngineImage} {
		if _, err := cli.ImageInspect(ctx, ref); !client.IsErrNotFound(err) {
			t.Errorf("image %s is still there: %v", ref, err)
		}
	}
	if _, err := os.Stat(m.stateDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the key is still there: %v", err)
	}
}

// Runs the real image in TAKO_FUGU_TEST_PRO_IMAGE, best named by its digest.
func TestProWithDocker(t *testing.T) {
	img := os.Getenv("TAKO_FUGU_TEST_PRO_IMAGE")
	if img == "" {
		t.Skip("no image given")
	}
	ctx := t.Context()
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ContainerInspect(ctx, proName); !client.IsErrNotFound(err) {
		t.Fatalf("%s exists on this machine", proName)
	}
	if _, err := cli.NetworkInspect(ctx, networkName, network.InspectOptions{}); client.IsErrNotFound(err) {
		if _, err := cli.NetworkCreate(ctx, networkName, network.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cli.NetworkRemove(context.Background(), networkName) })
	}
	m := New(cli, nil, t.TempDir(), t.TempDir())
	do := func(req ProRequest) error {
		req.Image = img
		raw, _ := json.Marshal(req)
		return m.HandlePro(ctx, string(raw))
	}
	t.Cleanup(func() { _ = m.removePro(context.Background(), ProRequest{Purge: true, Image: img}) })
	id := func() string {
		info, err := cli.ContainerInspect(ctx, proName)
		if err != nil {
			return ""
		}
		return info.ID
	}
	token := strings.Repeat("t", 40)
	if err := do(ProRequest{Token: token}); err != nil {
		t.Fatal(err)
	}
	first := id()
	if err := do(ProRequest{Token: token}); err != nil || id() != first {
		t.Errorf("the same again: %v, another container: %v", err, id() != first)
	}
	if err := cli.ContainerStop(ctx, proName, container.StopOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := do(ProRequest{Token: token}); err != nil || id() != first {
		t.Errorf("after a stop: %v", err)
	}
	if err := do(ProRequest{Token: token + "2"}); err != nil || id() == first {
		t.Errorf("a new token: %v", err)
	}
	if err := do(ProRequest{Remove: true}); err != nil || id() != "" {
		t.Errorf("remove: %v", err)
	}
	if _, err := cli.VolumeInspect(ctx, proVolume); err != nil {
		t.Errorf("the statistics are gone: %v", err)
	}
	if err := do(ProRequest{Remove: true, Purge: true}); err != nil {
		t.Errorf("purge: %v", err)
	}
	if _, err := cli.VolumeInspect(ctx, proVolume); !client.IsErrNotFound(err) {
		t.Errorf("the statistics stayed: %v", err)
	}
}
