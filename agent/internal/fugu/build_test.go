package fugu

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/buildinfo"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
)

// Builds Fugu from a copy of the repository in TAKO_FUGU_TEST_SOURCE and runs it.
func TestBuildWithDocker(t *testing.T) {
	source, engine := os.Getenv("TAKO_FUGU_TEST_SOURCE"), os.Getenv("TAKO_FUGU_TEST_ENGINE_IMAGE")
	if source == "" || engine == "" {
		t.Skip("no source given")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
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
	const img = "tako-fugu-build-test:nightly"
	was := buildinfo.Commit
	t.Cleanup(func() {
		buildinfo.Commit = was
		for _, name := range []string{proxyName, engineName} {
			_ = cli.ContainerRemove(context.Background(), name, container.RemoveOptions{Force: true})
		}
		_ = cli.VolumeRemove(context.Background(), proxyVolume, true)
		_ = cli.VolumeRemove(context.Background(), engineVolume, true)
		_, _ = cli.ImageRemove(context.Background(), img, image.RemoveOptions{Force: true})
	})

	repo := filepath.Join(t.TempDir(), "fugu")
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("clone", "-q", "--branch", "main", source, repo)
	commit := func(file, add string) string {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(repo, file), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(add); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		run("-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.test", "commit", "-qam", "test")
		return run("-C", repo, "rev-parse", "HEAD")
	}
	// What runs, and which commit it is from.
	running := func() (string, string) {
		t.Helper()
		info, err := cli.ContainerInspect(ctx, proxyName)
		if err != nil || !info.State.Running {
			t.Fatalf("Fugu does not run: %v", err)
		}
		return info.ID, info.Config.Labels[revisionLabel]
	}
	update := func(tako string) error {
		buildinfo.Commit = tako
		return New(cli, nil, filepath.Join(filepath.Dir(repo), "state"), filepath.Dir(repo)).Update(ctx)
	}

	m := New(cli, nil, filepath.Join(filepath.Dir(repo), "state"), filepath.Dir(repo))
	handle := func(req Request) error {
		raw, _ := json.Marshal(req)
		_, err := m.Handle(ctx, string(raw))
		return err
	}
	req := Request{Image: img, Source: "file://" + repo, EngineImage: engine, Revision: 1, Policy: json.RawMessage(`{"revision":1,"services":{}}`)}
	buildinfo.Commit = "one"
	if err := update("one"); err != nil {
		t.Errorf("an update without an installation: %v", err)
	}
	nowhere := req
	nowhere.Source = "file:///not-there"
	if err := handle(nowhere); err == nil || !strings.Contains(err.Error(), "could not download the source") {
		t.Errorf("a source that is not there: %v", err)
	}
	if _, err := cli.ContainerInspect(ctx, engineName); !client.IsErrNotFound(err) {
		t.Errorf("CrowdSec runs without Fugu: %v", err)
	}

	start := time.Now()
	if err := handle(req); err != nil {
		t.Fatalf("install: %v", err)
	}
	t.Logf("installed after %v", time.Since(start))
	first, from := running()
	if want := run("-C", repo, "rev-parse", "HEAD"); from != want {
		t.Errorf("built from %q, not %s", from, want)
	}

	if err := update("two"); err != nil {
		t.Errorf("the same commit: %v", err)
	}
	if now, _ := running(); now != first {
		t.Error("Fugu started again without a change")
	}

	next := commit("src/main.rs", "\n// changed\n")
	if err := handle(req); err != nil {
		t.Fatal(err)
	}
	if err := update("two"); err != nil {
		t.Fatal(err)
	}
	if now, _ := running(); now != first {
		t.Error("a new commit was built without an update of Tako")
	}
	if err := update("three"); err != nil {
		t.Fatalf("update: %v", err)
	}
	second, from := running()
	if second == first || from != next {
		t.Errorf("after the update it is from %q, not %s", from, next)
	}

	commit("src/main.rs", "\nthis is not rust\n")
	if err := update("four"); err == nil || !strings.Contains(err.Error(), "could not build it") {
		t.Errorf("a commit that does not build: %v", err)
	}
	if now, _ := running(); now != second {
		t.Error("a build that failed touched what runs")
	}

	req.Remove = true
	if err := handle(req); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ImageInspect(ctx, img); !client.IsErrNotFound(err) {
		t.Errorf("the image is still there, so the next installation would be old: %v", err)
	}
}
