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
)

func TestTheLogStaysUntilTheMasterHasIt(t *testing.T) {
	m := New(nil, t.TempDir(), t.TempDir())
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
	again := New(nil, m.stateDir, t.TempDir())
	if from, _ := again.log.position(); from != "2026-01-01T00:00:03Z" {
		t.Errorf("a new agent reads on from %q", from)
	}
}

func TestABatchFitsAMessageAndAFullQueueWaits(t *testing.T) {
	m := New(nil, t.TempDir(), t.TempDir())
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

// Runs the real images: TAKO_FUGU_TEST_IMAGE and TAKO_FUGU_TEST_ENGINE_IMAGE.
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
	m := New(cli, filepath.Join(t.TempDir(), "fugu"), dynamic)
	t.Cleanup(func() {
		for _, name := range []string{proxyName, engineName} {
			_ = cli.ContainerRemove(context.Background(), name, container.RemoveOptions{Force: true})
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
	if _, err := handle(Request{Remove: true}); err != nil {
		t.Fatalf("no route goes through Fugu, but: %v", err)
	}
	for _, name := range []string{proxyName, engineName} {
		if _, err := cli.ContainerInspect(ctx, name); !client.IsErrNotFound(err) {
			t.Errorf("%s is still there: %v", name, err)
		}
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
