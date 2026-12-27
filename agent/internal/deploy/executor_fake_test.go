package deploy

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/traefik"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/errdefs"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

type fakeDockerEngine struct {
	mu                sync.Mutex
	containers        []types.Container
	createdConfigs    []*container.Config
	createdHosts      []*container.HostConfig
	createdNetworks   []*network.NetworkingConfig
	createdNames      []string
	stoppedIDs        []string
	removedIDs        []string
	startedIDs        []string
	pulledImages      []string
	builtOpts         []types.ImageBuildOptions
	cachedImages      map[string]bool
	imageLabels       map[string]string
	imageEnv          []string
	pullErr           error
	buildErr          error
	buildStreamBody   string
	createErr         error
	startErrSeq       []error
	startCalls        int
	inspectFn         func(id string, call int) (types.ContainerJSON, error)
	inspectCalls      map[string]int
	listErr           error
	networkConnects   []string
	networkConnectErr error
	volumes           []*volume.Volume
	volumeErr         error
	nextContainerSeq  int
	containerLogs     map[string]string
	missingPaths      func(path string) bool
}

func newFakeDockerEngine() *fakeDockerEngine {
	return &fakeDockerEngine{
		cachedImages: make(map[string]bool),
		inspectCalls: make(map[string]int),
	}
}

func (f *fakeDockerEngine) ListContainers(_ context.Context, all bool) ([]types.Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []types.Container
	for _, c := range f.containers {
		if all || c.State != "exited" {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeDockerEngine) NetworkConnect(_ context.Context, networkID, containerID string, _ *network.EndpointSettings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.networkConnects = append(f.networkConnects, networkID+"<-"+containerID)
	return f.networkConnectErr
}

func (f *fakeDockerEngine) ContainerLogs(_ context.Context, containerID string, _ int) (string, error) {
	out, ok := f.containerLogs[containerID]
	if !ok {
		return "", fmt.Errorf("no such container: %s", containerID)
	}
	return out, nil
}

func (f *fakeDockerEngine) ContainerStatPath(_ context.Context, _, path string) (container.PathStat, error) {
	if f.missingPaths != nil && f.missingPaths(path) {
		return container.PathStat{}, errdefs.NotFound(errors.New("no such file"))
	}
	return container.PathStat{Name: path}, nil
}

func (f *fakeDockerEngine) VolumeList(_ context.Context, options volume.ListOptions) (volume.ListResponse, error) {
	var out []*volume.Volume
	for _, v := range f.volumes {
		if options.Filters.MatchKVList("label", v.Labels) {
			out = append(out, v)
		}
	}
	return volume.ListResponse{Volumes: out}, f.volumeErr
}

func (f *fakeDockerEngine) ImagePull(_ context.Context, refStr string, _ image.PullOptions) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pulledImages = append(f.pulledImages, refStr)
	if f.pullErr != nil {
		return nil, f.pullErr
	}
	return io.NopCloser(strings.NewReader("pulled")), nil
}

func (f *fakeDockerEngine) ImageInspectWithRaw(_ context.Context, imageID string) (types.ImageInspect, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cachedImages[imageID] {
		raw, _ := json.Marshal(map[string]any{"Id": "sha256:cached", "Config": map[string]any{"Labels": f.imageLabels, "Env": f.imageEnv}})
		var img types.ImageInspect
		err := json.Unmarshal(raw, &img)
		return img, raw, err
	}
	return types.ImageInspect{}, nil, errors.New("image not found")
}

func (f *fakeDockerEngine) ImageBuild(_ context.Context, buildContext io.Reader, options types.ImageBuildOptions) (types.ImageBuildResponse, error) {
	// Drain tar stream so pipe writer goroutine finishes cleanly.
	_, _ = io.Copy(io.Discard, buildContext)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.builtOpts = append(f.builtOpts, options)
	if f.buildErr != nil {
		return types.ImageBuildResponse{}, f.buildErr
	}
	body := f.buildStreamBody
	if body == "" {
		body = "{\"stream\":\"Step 1/2 : FROM alpine\\n\"}\n{\"stream\":\"Successfully built 123456\\n\"}\nplain output\n"
	}
	return types.ImageBuildResponse{
		Body: io.NopCloser(strings.NewReader(body)),
	}, nil
}

func (f *fakeDockerEngine) ContainerStop(_ context.Context, containerID string, _ container.StopOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stoppedIDs = append(f.stoppedIDs, containerID)
	return nil
}

func (f *fakeDockerEngine) ContainerRemove(_ context.Context, containerID string, _ container.RemoveOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removedIDs = append(f.removedIDs, containerID)
	return nil
}

func (f *fakeDockerEngine) ContainerCreate(_ context.Context, config *container.Config, hostConfig *container.HostConfig, networkingConfig *network.NetworkingConfig, _ *ocispec.Platform, containerName string) (container.CreateResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return container.CreateResponse{}, f.createErr
	}
	f.nextContainerSeq++
	id := fmt.Sprintf("ctr%012d", f.nextContainerSeq)
	f.createdConfigs = append(f.createdConfigs, config)
	f.createdHosts = append(f.createdHosts, hostConfig)
	f.createdNames = append(f.createdNames, containerName)
	f.createdNetworks = append(f.createdNetworks, networkingConfig)
	return container.CreateResponse{ID: id}, nil
}

func (f *fakeDockerEngine) ContainerStart(_ context.Context, containerID string, _ container.StartOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	idx := f.startCalls
	f.startCalls++
	f.startedIDs = append(f.startedIDs, containerID)
	if idx < len(f.startErrSeq) {
		return f.startErrSeq[idx]
	}
	return nil
}

func (f *fakeDockerEngine) ContainerInspect(_ context.Context, containerID string) (types.ContainerJSON, error) {
	f.mu.Lock()
	if f.inspectCalls == nil {
		f.inspectCalls = make(map[string]int)
	}
	call := f.inspectCalls[containerID]
	f.inspectCalls[containerID] = call + 1
	fn := f.inspectFn
	f.mu.Unlock()

	if fn != nil {
		return fn(containerID, call)
	}
	return types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			ID:    containerID,
			Image: "sample:latest",
			State: &types.ContainerState{
				Running: true,
				Health:  &types.Health{Status: "healthy"},
			},
		},
		Config: &container.Config{Image: "sample:latest"},
	}, nil
}

func newTestExecutor(eng dockerEngine) *Executor {
	return &Executor{
		dockerCli:            eng,
		probeInterval:        1 * time.Millisecond,
		traefikConvergeDelay: 0,
	}
}

func TestExecuteDeploy_FakeDockerFullLifecycleAndPortFallback(t *testing.T) {
	dynDir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynDir)

	eng := newFakeDockerEngine()
	// First start fails with port already allocated, second fallback succeeds.
	eng.startErrSeq = []error{errors.New("Bind for 0.0.0.0:8080 failed: port is already allocated"), nil}
	// First inspect returns "starting", second returns "healthy".
	eng.inspectFn = func(id string, call int) (types.ContainerJSON, error) {
		st := "healthy"
		if call == 0 {
			st = "starting"
		}
		return types.ContainerJSON{
			ContainerJSONBase: &types.ContainerJSONBase{
				ID: id,
				State: &types.ContainerState{
					Running: true,
					Health:  &types.Health{Status: st},
				},
			},
		}, nil
	}

	exec := newTestExecutor(eng)
	var logs []*takov1.DeployLogChunk
	req := &takov1.DeployRequest{
		DeploymentId:  "dep-abc123456789",
		ServiceId:     "srv-1",
		ServiceName:   "web-api",
		CommitHash:    "deadbeef1234",
		Image:         "postgres:16-alpine",
		Ports:         []int32{8080},
		PublishToHost: true,
		CpuLimit:      1.5,
		MemoryLimitMb: 512,
		Domains:       []string{"deadbeef-web-api.10.0.0.1.sslip.io", "api.example.com"},
		EnvVars: map[string]string{
			"_TAKO_REGISTRY_AUTH":            "dXNlcjpwYXNz",
			"APP_ENV":                        "prod",
			"TAKO_HEALTHCHECK_PATH":          "/health",
			"TAKO_HEALTHCHECK_INTERVAL":      "10",
			"TAKO_HEALTHCHECK_TIMEOUT":       "3",
			"TAKO_HEALTHCHECK_RETRIES":       "2",
			"TAKO_HEALTHCHECK_INITIAL_DELAY": "1",
			"TAKO_HEALTHCHECK_PORT":          "8080",
		},
	}

	if err := exec.ExecuteDeployWithCallback(context.Background(), req, func(c *takov1.DeployLogChunk) {
		logs = append(logs, c)
	}); err != nil {
		t.Fatalf("ExecuteDeployWithCallback failed: %v", err)
	}

	if len(eng.pulledImages) != 1 || eng.pulledImages[0] != "postgres:16-alpine" {
		t.Fatalf("expected pull postgres:16-alpine, got %v", eng.pulledImages)
	}
	// Two creates: initial with host port, then fallback without host port.
	if len(eng.createdHosts) != 2 {
		t.Fatalf("expected 2 container creates (port fallback), got %d", len(eng.createdHosts))
	}
	if len(eng.createdHosts[0].PortBindings) == 0 || len(eng.createdHosts[1].PortBindings) != 0 {
		t.Fatalf("expected fallback create to drop PortBindings")
	}
	// Postgres volume bind & resource limits applied
	if len(eng.createdHosts[0].Binds) != 1 || !strings.Contains(eng.createdHosts[0].Binds[0], "/var/lib/postgresql/data") {
		t.Fatalf("expected postgres bind, got %v", eng.createdHosts[0].Binds)
	}
	if eng.createdHosts[0].Resources.NanoCPUs != 1_500_000_000 || eng.createdHosts[0].Resources.Memory != 512*1024*1024 {
		t.Fatalf("unexpected resource limits: %+v", eng.createdHosts[0].Resources)
	}
	// Internal _TAKO_ env var must be stripped
	for _, kv := range eng.createdConfigs[0].Env {
		if strings.HasPrefix(kv, "_TAKO_") {
			t.Fatalf("internal env leaked into container: %s", kv)
		}
	}
	// Canonical route promoted after health check
	if _, err := os.Stat(filepath.Join(dynDir, "web-api.yml")); err != nil {
		t.Fatalf("expected canonical Traefik config web-api.yml: %v", err)
	}
	if logs[len(logs)-1].GetStep() != "Live" {
		t.Fatalf("expected final Live log, got %s", logs[len(logs)-1].GetStep())
	}
}

func TestExecuteDeploy_HealthFailureCases(t *testing.T) {
	cases := []struct {
		name    string
		state   *types.ContainerState
		errWant string
	}{
		{
			name:    "premature exit",
			state:   &types.ContainerState{Running: false, ExitCode: 137, Error: "boom"},
			errWant: "exited prematurely",
		},
		{
			name:    "oom killed",
			state:   &types.ContainerState{Running: true, OOMKilled: true},
			errWant: "OOM killer",
		},
		{
			name:    "unhealthy status",
			state:   &types.ContainerState{Running: true, Health: &types.Health{Status: "unhealthy"}},
			errWant: "unhealthy",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dynDir := t.TempDir()
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynDir)
			eng := newFakeDockerEngine()
			eng.pullErr = errors.New("offline")
			eng.cachedImages["redis:7"] = true
			eng.inspectFn = func(id string, _ int) (types.ContainerJSON, error) {
				return types.ContainerJSON{
					ContainerJSONBase: &types.ContainerJSONBase{ID: id, State: tc.state},
				}, nil
			}
			exec := newTestExecutor(eng)
			err := exec.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-fail1",
				ServiceId:    "srv-fail",
				ServiceName:  "fail-app",
				CommitHash:   "11223344",
				Image:        "redis:7",
				Domains:      []string{"11223344-fail-app.10.0.0.1.sslip.io"},
			}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.errWant) {
				t.Fatalf("got err=%v want substring %q", err, tc.errWant)
			}
			// Preview config should be cleaned up on failure
			if _, statErr := os.Stat(filepath.Join(dynDir, "fail-app-11223344.yml")); !os.IsNotExist(statErr) {
				t.Fatalf("expected preview route file removed on failure")
			}
		})
	}
}

func TestExecuteDeploy_StartFailureAndNoProbeStability(t *testing.T) {
	t.Run("start failure returns error", func(t *testing.T) {
		dynDir := t.TempDir()
		t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynDir)
		eng := newFakeDockerEngine()
		eng.startErrSeq = []error{errors.New("driver failure")}
		exec := newTestExecutor(eng)
		err := exec.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "dep-startfail",
			ServiceId:    "srv-sf",
			ServiceName:  "sf-app",
			Image:        "mysql:8",
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to start container") {
			t.Fatalf("expected start failure, got %v", err)
		}
	})

	t.Run("no health probe passes after stability check", func(t *testing.T) {
		dynDir := t.TempDir()
		t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynDir)
		eng := newFakeDockerEngine()
		eng.inspectFn = func(id string, _ int) (types.ContainerJSON, error) {
			return types.ContainerJSON{
				ContainerJSONBase: &types.ContainerJSONBase{
					ID:    id,
					State: &types.ContainerState{Running: true},
				},
			}, nil
		}
		exec := newTestExecutor(eng)
		err := exec.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "dep-stable",
			ServiceId:    "srv-st",
			ServiceName:  "static-app",
			Image:        "nginx:alpine",
		}, nil)
		if err != nil {
			t.Fatalf("expected stable container to pass, got %v", err)
		}
	})
}

func TestReleaseServiceHostPort(t *testing.T) {
	eng := newFakeDockerEngine()
	eng.containers = []types.Container{
		// Current container -> skipped
		{ID: "ctr-current-001", Names: []string{"/tako-app-demo-new12345"}, Labels: map[string]string{"tako.service.id": "srv-1"}, Ports: []types.Port{{PublicPort: 8080}}},
		// Unrelated service -> skipped
		{ID: "ctr-other-002", Names: []string{"/tako-app-other-11111111"}, Labels: map[string]string{"tako.service.id": "srv-other"}, Ports: []types.Port{{PublicPort: 8080}}},
		// Same service without conflicting port -> skipped
		{ID: "ctr-noport-003", Names: []string{"/tako-app-demo-old00000"}, Labels: map[string]string{"tako.service.id": "srv-1"}},
		// Conflicting container with inspect success -> stop, remove, recreate without host port
		{ID: "ctr-conflict-04", Names: []string{"/tako-app-demo-old11111"}, Labels: map[string]string{"tako.service.id": "srv-1"}, Ports: []types.Port{{PublicPort: 8080}}},
		// Conflicting container with inspect error -> stopped only
		{ID: "ctr-broken-0005", Names: []string{"/tako-app-demo-old22222"}, Ports: []types.Port{{PublicPort: 8080}}},
	}
	eng.inspectFn = func(id string, _ int) (types.ContainerJSON, error) {
		if id == "ctr-broken-0005" {
			return types.ContainerJSON{}, errors.New("inspect failed")
		}
		return types.ContainerJSON{
			ContainerJSONBase: &types.ContainerJSONBase{ID: id, Image: "tako/demo:old11111"},
			Config:            &container.Config{Hostname: "old-host", Image: "tako/demo:old11111"},
		}, nil
	}

	exec := newTestExecutor(eng)
	var msgs []string
	exec.releaseServiceHostPort(context.Background(), "srv-1", "demo", "tako-app-demo-new12345", 8080, func(_, msg string, _ bool) {
		msgs = append(msgs, msg)
	})

	if len(eng.stoppedIDs) != 2 {
		t.Fatalf("expected 2 conflicting containers stopped, got %v", eng.stoppedIDs)
	}
	if len(eng.createdNames) != 1 || eng.createdNames[0] != "tako-app-demo-old11111" {
		t.Fatalf("expected old11111 recreated without host port, got %v", eng.createdNames)
	}
	if len(eng.createdHosts[0].PortBindings) != 0 {
		t.Fatalf("recreated container must not bind host port")
	}
}

func TestPruneOldDeployments(t *testing.T) {
	dynDir := t.TempDir()
	// Create an orphaned preview YAML, a valid YAML, and an empty YAML
	orphanFile := filepath.Join(dynDir, "demo-orphaned.yml")
	validFile := filepath.Join(dynDir, "demo-rev1.yml")
	prunedFile := filepath.Join(dynDir, "demo-rev3.yml")
	emptyFile := filepath.Join(dynDir, "empty.yml")
	_ = os.WriteFile(orphanFile, []byte("http: {}"), 0o644)
	_ = os.WriteFile(validFile, []byte("http: {}"), 0o644)
	_ = os.WriteFile(prunedFile, []byte("http: {}"), 0o644)
	_ = os.WriteFile(emptyFile, nil, 0o644)

	eng := newFakeDockerEngine()
	eng.containers = []types.Container{
		{ID: "ctr-newest-0001", Names: []string{"/tako-app-demo-rev1"}, Labels: map[string]string{"tako.service.id": "srv-1", "tako.commit.prefix": "rev1"}, Created: 300},
		{ID: "ctr-middle-0002", Names: []string{"/tako-app-demo-rev2"}, Labels: map[string]string{"tako.service.id": "srv-1", "tako.commit.prefix": "rev2"}, Created: 200},
		{ID: "ctr-oldest-0003", Names: []string{"/tako-app-demo-rev3"}, Labels: map[string]string{"tako.service.id": "srv-1"}, Created: 100},
		{ID: "ctr-other-00004", Names: []string{"/tako-app-other-rev1"}, Labels: map[string]string{"tako.service.id": "srv-2"}, Created: 50},
	}

	exec := newTestExecutor(eng)
	exec.pruneOldDeployments(context.Background(), &takov1.DeployRequest{
		ServiceId:   "srv-1",
		ServiceName: "demo",
		EnvVars:     map[string]string{"TAKO_PREVIEW_RETENTION": "2"},
	}, "", dynDir, func(_, _ string, _ bool) {})

	// Only oldest container for srv-1 should be pruned
	if len(eng.removedIDs) != 1 || eng.removedIDs[0] != "ctr-oldest-0003" {
		t.Fatalf("expected ctr-oldest-0003 pruned, got %v", eng.removedIDs)
	}
	if _, err := os.Stat(orphanFile); !os.IsNotExist(err) {
		t.Fatalf("orphan route file should be removed")
	}
	if _, err := os.Stat(emptyFile); !os.IsNotExist(err) {
		t.Fatalf("empty route file should be removed")
	}
	if _, err := os.Stat(prunedFile); !os.IsNotExist(err) {
		t.Fatalf("pruned container route file should be removed")
	}
	if _, err := os.Stat(validFile); err != nil {
		t.Fatalf("active route file should remain: %v", err)
	}
}

// The names of "demo-api" start like revisions of "demo".
func TestPruneOldDeployments_LeavesServicesWithALongerName(t *testing.T) {
	dynDir := t.TempDir()
	if err := traefik.WriteDynamicConfig(dynDir, traefik.RouteConfig{
		ServiceName: "demo-api", Domains: []string{"api.test"}, TargetPort: 80,
	}); err != nil {
		t.Fatal(err)
	}
	other := map[string]string{"tako.service.id": "srv-2", "tako.service.name": "demo-api"}
	eng := newFakeDockerEngine()
	eng.containers = []types.Container{
		{ID: "demo-new", Names: []string{"/tako-app-demo-rev1"}, Labels: map[string]string{"tako.service.id": "srv-1"}, Created: 900},
		{ID: "api-1", Names: []string{"/tako-app-demo-api-0badcafe"}, Labels: other, Created: 300},
		{ID: "api-2", Names: []string{"/tako-app-demo-api-1badcafe"}, Labels: other, Created: 200},
		{ID: "stack-db", Names: []string{"/tako-app-demo-stack-db-1"}, Labels: map[string]string{"com.docker.compose.project": "tako-app-demo-stack"}, Created: 100},
	}
	newTestExecutor(eng).pruneOldDeployments(context.Background(), &takov1.DeployRequest{
		ServiceId: "srv-1", ServiceName: "demo", EnvVars: map[string]string{"TAKO_PREVIEW_RETENTION": "1"},
	}, "", dynDir, func(_, _ string, _ bool) {})

	if len(eng.removedIDs) != 0 {
		t.Errorf("removed containers of other services: %v", eng.removedIDs)
	}
	if _, err := os.Stat(filepath.Join(dynDir, "demo-api.yml")); err != nil {
		t.Errorf("the routes of demo-api are gone: %v", err)
	}
}

func initLocalRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("git", "init", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	run("config", "user.email", "test@gettako.dev")
	run("config", "user.name", "Test")
	for name, content := range files {
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("commit", "-m", "initial commit")
	return dir, run("rev-parse", "HEAD")
}

func TestHandleGitBuild_CachedAndImageBuild(t *testing.T) {
	t.Run("reuses cached local image for explicit commit", func(t *testing.T) {
		eng := newFakeDockerEngine()
		eng.cachedImages["tako/app:abc12345"] = true
		exec := newTestExecutor(eng)
		req := &takov1.DeployRequest{
			ServiceName: "app",
			CommitHash:  "abc12345",
			Repository:  "https://example.invalid/unused.git",
		}
		eng.imageLabels = map[string]string{buildInputsLabel: buildInputs(req, "abc12345")}
		hash, err := exec.handleGitBuild(context.Background(), req, "tako/app:abc12345", func(_, _ string, _ bool) {})
		if err != nil || hash != "abc12345" {
			t.Fatalf("expected cached hit abc12345, got hash=%q err=%v", hash, err)
		}
	})

	t.Run("rebuilds the same commit when the Dockerfile setting changed", func(t *testing.T) {
		repoDir, commit := initLocalRepo(t, map[string]string{"README.md": "hello"})
		eng := newFakeDockerEngine()
		eng.cachedImages["tako/app:x"] = true
		exec := newTestExecutor(eng)
		build := func(dockerfile string) {
			t.Helper()
			req := &takov1.DeployRequest{ServiceName: "app", CommitHash: commit, Repository: repoDir, Dockerfile: dockerfile}
			if _, err := exec.handleGitBuild(context.Background(), req, "tako/app:x", func(_, _ string, _ bool) {}); err != nil {
				t.Fatal(err)
			}
			eng.imageLabels = eng.builtOpts[len(eng.builtOpts)-1].Labels
		}
		for i, step := range []struct {
			dockerfile string
			builds     int
		}{{"FROM alpine:3.20\n", 1}, {"FROM alpine:3.20\n", 1}, {"FROM alpine:3.21\n", 2}} {
			if build(step.dockerfile); len(eng.builtOpts) != step.builds {
				t.Fatalf("deploy %d: %d builds so far, want %d", i+1, len(eng.builtOpts), step.builds)
			}
		}
	})

	t.Run("builds local node repo with docker.io auth and auto Dockerfile", func(t *testing.T) {
		repoDir, commit := initLocalRepo(t, map[string]string{
			"package.json": `{"name":"demo","version":"1.0.0"}`,
		})
		eng := newFakeDockerEngine()
		exec := newTestExecutor(eng)
		authJSON := `{"username":"u","password":"p","serveraddress":"https://index.docker.io/v1/"}`
		hash, err := exec.handleGitBuild(context.Background(), &takov1.DeployRequest{
			ServiceName: "node-demo",
			Repository:  repoDir,
			EnvVars: map[string]string{
				"_TAKO_REGISTRY_AUTH": base64.StdEncoding.EncodeToString([]byte(authJSON)),
			},
		}, "tako/node-demo:latest", func(_, _ string, _ bool) {})
		if err != nil {
			t.Fatalf("handleGitBuild failed: %v", err)
		}
		if hash != commit {
			t.Fatalf("got hash %q want %q", hash, commit)
		}
		if len(eng.builtOpts) != 1 {
			t.Fatalf("expected 1 ImageBuild call, got %d", len(eng.builtOpts))
		}
		if _, ok := eng.builtOpts[0].AuthConfigs["docker.io"]; !ok {
			t.Fatalf("expected docker.io auth config alias, got %+v", eng.builtOpts[0].AuthConfigs)
		}
	})

	t.Run("propagates docker build stream error", func(t *testing.T) {
		repoDir, _ := initLocalRepo(t, map[string]string{
			"go.mod": "module demo\ngo 1.24\n",
		})
		eng := newFakeDockerEngine()
		eng.buildStreamBody = "{\"error\":\"syntax error in Dockerfile\"}\n"
		exec := newTestExecutor(eng)
		_, err := exec.handleGitBuild(context.Background(), &takov1.DeployRequest{
			ServiceName: "go-demo",
			Repository:  repoDir,
		}, "tako/go-demo:latest", func(_, _ string, _ bool) {})
		if err == nil || !strings.Contains(err.Error(), "syntax error in Dockerfile") {
			t.Fatalf("expected build stream error, got %v", err)
		}
	})

	t.Run("supports inline Dockerfile and path traversal sanitization", func(t *testing.T) {
		repoDir, _ := initLocalRepo(t, map[string]string{
			"README.md": "hello",
		})
		eng := newFakeDockerEngine()
		exec := newTestExecutor(eng)
		_, err := exec.handleGitBuild(context.Background(), &takov1.DeployRequest{
			ServiceName: "inline-demo",
			Repository:  repoDir,
			Dockerfile:  "FROM alpine:3.20\nCMD [\"true\"]",
		}, "tako/inline-demo:latest", func(_, _ string, _ bool) {})
		if err != nil {
			t.Fatalf("inline dockerfile build failed: %v", err)
		}

		// Path traversal in Dockerfile falls back to safe "Dockerfile"
		_, err = exec.handleGitBuild(context.Background(), &takov1.DeployRequest{
			ServiceName: "safe-demo",
			Repository:  repoDir,
			Dockerfile:  "../../etc/passwd",
		}, "tako/safe-demo:latest", func(_, _ string, _ bool) {})
		if err != nil {
			t.Fatalf("fallback dockerfile build failed: %v", err)
		}
		if eng.builtOpts[1].Dockerfile != "Dockerfile" {
			t.Fatalf("expected sanitized Dockerfile, got %q", eng.builtOpts[1].Dockerfile)
		}
	})

	t.Run("createTarArchive excludes .git", func(t *testing.T) {
		repoDir, _ := initLocalRepo(t, map[string]string{"app.txt": "ok"})
		r, err := createTarArchive(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, r); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(buf.Bytes(), []byte(".git/HEAD")) {
			t.Fatalf("tar archive must exclude .git directory")
		}
	})
}

func TestExecuteDeploy_PullFailureIsTheHeadlineError(t *testing.T) {
	deploy := func(eng *fakeDockerEngine, env map[string]string) (error, *fakeDockerEngine) {
		t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
		exec := newTestExecutor(eng)
		err := exec.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "dep-pull",
			ServiceId:    "srv-pull",
			ServiceName:  "pull-app",
			Image:        "registry.example.com/app:v2",
			EnvVars:      env,
		}, nil)
		return err, eng
	}

	t.Run("wrong registry credentials fail at once", func(t *testing.T) {
		eng := newFakeDockerEngine()
		eng.pullErr = errors.New("401 Unauthorized")
		err, _ := deploy(eng, map[string]string{"_TAKO_REGISTRY_AUTH": "abc"})
		if err == nil || !strings.Contains(err.Error(), "pull failed") || !strings.Contains(err.Error(), "401 Unauthorized") {
			t.Fatalf("expected a pull failed error naming 401, got %v", err)
		}
		if len(eng.createdNames) != 0 {
			t.Fatal("no container may be created after a failed authenticated pull, even with a stale local image")
		}
	})

	t.Run("credentials set and image cached still fails", func(t *testing.T) {
		eng := newFakeDockerEngine()
		eng.pullErr = errors.New("401 Unauthorized")
		eng.cachedImages["registry.example.com/app:v2"] = true
		if err, _ := deploy(eng, map[string]string{"_TAKO_REGISTRY_AUTH": "abc"}); err == nil || !strings.Contains(err.Error(), "pull failed") {
			t.Fatalf("a stale local image must not hide a failed authenticated pull, got %v", err)
		}
	})

	t.Run("offline with no local image fails", func(t *testing.T) {
		eng := newFakeDockerEngine()
		eng.pullErr = errors.New("dial tcp: lookup registry.example.com: no such host")
		if err, _ := deploy(eng, nil); err == nil || !strings.Contains(err.Error(), "pull failed") {
			t.Fatalf("expected pull failed, got %v", err)
		}
	})

	t.Run("container creation failure is not softened", func(t *testing.T) {
		eng := newFakeDockerEngine()
		eng.createErr = errors.New("No such image: registry.example.com/app:v2")
		err, _ := deploy(eng, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to create container") {
			t.Fatalf("expected failed to create container, got %v", err)
		}
	})
}

func TestExecuteDeploy_StalePreviewDoesNotOutrankCanonicalRoute(t *testing.T) {
	dynDir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynDir)
	canonical := "web-10-0-0-1.sslip.io"
	eng := newFakeDockerEngine()
	deployRev := func(depID, commit string) {
		exec := newTestExecutor(eng)
		err := exec.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: depID, ServiceId: "srv-web", ServiceName: "web", CommitHash: commit,
			Image: "nginx:alpine", Domains: []string{canonical},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	// The preview host carries no commit prefix, so the preview file falls back to the canonical host.
	// The fake engine does not track created containers; list both revisions as running so their
	// preview files are not pruned as orphans.
	for _, c := range []string{"11111111", "22222222"} {
		eng.containers = append(eng.containers, types.Container{
			ID: "ctr-" + c, Names: []string{"/tako-app-web-" + c},
			Labels: map[string]string{"tako.service.id": "srv-web", "tako.commit.prefix": c},
		})
	}
	deployRev("dep-1", "11111111aaaa")
	deployRev("dep-2", "22222222bbbb")

	old, err := os.ReadFile(filepath.Join(dynDir, "web-11111111.yml"))
	if err != nil {
		t.Fatalf("old revision preview file missing: %v", err)
	}
	live, err := os.ReadFile(filepath.Join(dynDir, "web.yml"))
	if err != nil {
		t.Fatalf("canonical file missing: %v", err)
	}
	if !strings.Contains(string(old), "priority: 99") || !strings.Contains(string(live), "priority: 100") {
		t.Fatalf("old revision must rank below the live canonical route.\nold:\n%s\nlive:\n%s", old, live)
	}
	if !strings.Contains(string(live), "-r0") && !strings.Contains(string(live), "22222222") {
		t.Fatalf("canonical route must point at the newest revision:\n%s", live)
	}
}

func TestExecuteDeploy_ScalingRemovesReplicasOfThePreviousCount(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	base := "tako-app-web-aaaa1111"
	other := "tako-app-web-bbbb2222"
	cases := []struct {
		name     string
		running  []string
		replicas string
		removed  []string
	}{
		{"1 to 2 removes the unsuffixed container", []string{base}, "2", []string{base}},
		{"3 to 2 removes the third replica", []string{base + "-r0", base + "-r1", base + "-r2"}, "2", []string{base + "-r2"}},
		{"2 to 1 removes both suffixed replicas", []string{base + "-r0", base + "-r1"}, "1", []string{base + "-r0", base + "-r1"}},
		{"another revision is left to retention", []string{other}, "2", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng := newFakeDockerEngine()
			for _, n := range tc.running {
				eng.containers = append(eng.containers, types.Container{
					ID: "id-" + n, Names: []string{"/" + n},
					Labels: map[string]string{"tako.service.id": "srv-web", "tako.commit.prefix": strings.TrimPrefix(strings.SplitN(n, "-r", 2)[0], "tako-app-web-")},
				})
			}
			exec := newTestExecutor(eng)
			err := exec.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
				DeploymentId: "dep-scale", ServiceId: "srv-web", ServiceName: "web", CommitHash: "aaaa1111ffff",
				Image: "nginx:alpine", EnvVars: map[string]string{"_TAKO_REPLICAS": tc.replicas},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			removedByID := map[string]bool{}
			for _, id := range eng.removedIDs {
				removedByID[id] = true
			}
			for _, n := range tc.removed {
				if !removedByID["id-"+n] {
					t.Errorf("expected %s to be removed, removed: %v", n, eng.removedIDs)
				}
			}
			if len(tc.removed) == 0 && removedByID["id-"+other] {
				t.Errorf("a different revision must not be removed by scaling, removed: %v", eng.removedIDs)
			}
		})
	}
}

func TestExecuteDeploy_AutoscaleReplacesTheLiveRevision(t *testing.T) {
	dynDir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynDir)
	eng := newFakeDockerEngine()
	deploy := func(depID, replicas string, replaceLive bool) {
		env := map[string]string{"_TAKO_REPLICAS": replicas}
		if replaceLive {
			env["_TAKO_REPLACE_LIVE"] = "true"
		}
		err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: depID, ServiceId: "srv-web", ServiceName: "web", Image: "nginx:alpine",
			Domains: []string{"web-10-0-0-1.sslip.io"}, EnvVars: env,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	running := func(commit string, n int) {
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("tako-app-web-%s-r%d", commit, i)
			eng.containers = append(eng.containers, types.Container{
				ID: "id-" + name, Names: []string{"/" + name},
				Labels: map[string]string{"tako.service.id": "srv-web", "tako.commit.prefix": commit},
			})
		}
	}

	// Revision A (2 replicas) is live and an older real deploy B is kept for rollback.
	running("bbbbbbbb", 1)
	running("aaaaaaaa", 2)
	deploy("dep-aaaaaaaa1", "2", false)
	if hosts := strings.Join(readHosts(t, dynDir), ","); !strings.Contains(hosts, "tako-app-web-aaaaaaaa-r0") {
		t.Fatalf("setup: canonical route should list revision A, got %q", hosts)
	}

	// Autoscale to 3 creates revision C and must retire A, not B.
	running("cccccccc", 3)
	eng.removedIDs = nil
	deploy("dep-cccccccc1", "3", true)

	removed := map[string]bool{}
	for _, id := range eng.removedIDs {
		removed[id] = true
	}
	for _, want := range []string{"id-tako-app-web-aaaaaaaa-r0", "id-tako-app-web-aaaaaaaa-r1"} {
		if !removed[want] {
			t.Errorf("expected the replaced revision container %s to be removed, removed: %v", want, eng.removedIDs)
		}
	}
	for _, keep := range []string{"id-tako-app-web-bbbbbbbb-r0", "id-tako-app-web-cccccccc-r0"} {
		if removed[keep] {
			t.Errorf("%s must stay, removed: %v", keep, eng.removedIDs)
		}
	}

	// Without the flag a normal deploy keeps the previous revision for rollback.
	eng.removedIDs = nil
	running("dddddddd", 1)
	deploy("dep-dddddddd1", "1", false)
	for _, id := range eng.removedIDs {
		if strings.HasPrefix(id, "id-tako-app-web-cccccccc") {
			t.Errorf("a normal deploy must not remove the previous revision, removed: %v", eng.removedIDs)
		}
	}
}

func readHosts(t *testing.T, dir string) []string {
	t.Helper()
	return traefik.ServerHosts(dir, "web")
}
