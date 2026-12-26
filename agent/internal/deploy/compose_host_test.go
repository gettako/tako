package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// hostEngine is Docker on a node where the agent is a container: data is on the host in hostData,
// and /tmp/tako-compose of the host is hostTmp. Helper containers really run, on those folders.
type hostEngine struct {
	*fakeDockerEngine
	t              *testing.T
	hostname       string
	data, hostData string
	hostTmp        string
	helpers        map[string]*container.State
	scripts        map[string]string
	created        []string
	started, stops []string
	onStop         func()
}

func newHostEngine(t *testing.T) *hostEngine {
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	h := &hostEngine{
		fakeDockerEngine: newFakeDockerEngine(), t: t, hostname: hostname,
		data: filepath.Join(root, "data"), hostData: filepath.Join(root, "opt", "tako", "data", "agent"), hostTmp: filepath.Join(root, "tmp"),
		helpers: map[string]*container.State{}, scripts: map[string]string{},
	}
	t.Setenv("TAKO_COMPOSE_DIR", filepath.Join(h.data, "compose"))
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	return h
}

func (h *hostEngine) ContainerInspect(ctx context.Context, id string) (types.ContainerJSON, error) {
	if id == h.hostname {
		return types.ContainerJSON{
			ContainerJSONBase: &types.ContainerJSONBase{Image: "sha256:agent"},
			Mounts: []types.MountPoint{
				{Type: mount.TypeBind, Source: "/etc/os-release", Destination: "/etc/os-release"},
				{Type: mount.TypeBind, Source: h.hostData, Destination: h.data},
			},
		}, nil
	}
	if state := h.helpers[id]; state != nil {
		return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{State: state}}, nil
	}
	return h.fakeDockerEngine.ContainerInspect(ctx, id)
}

func (h *hostEngine) ContainerCreate(_ context.Context, cfg *container.Config, host *container.HostConfig, _ *network.NetworkingConfig, _ *ocispec.Platform, _ string) (container.CreateResponse, error) {
	if cfg.Image != "sha256:agent" {
		h.t.Errorf("helper runs from %q, want the image that is on the node", cfg.Image)
	}
	script := cfg.Entrypoint[2]
	for _, m := range host.Mounts {
		source := strings.Replace(m.Source, oldComposeDir, h.hostTmp, 1)
		if _, err := os.Stat(source); err != nil {
			return container.CreateResponse{}, fmt.Errorf("invalid mount config for type \"bind\": bind source path does not exist: %s", m.Source)
		}
		script = strings.ReplaceAll(script, m.Target, source)
	}
	id := fmt.Sprintf("helper-%d", len(h.created))
	h.created = append(h.created, script)
	h.scripts[id] = script
	h.helpers[id] = &container.State{Status: "created"}
	return container.CreateResponse{ID: id}, nil
}

func (h *hostEngine) ContainerStart(_ context.Context, id string, _ container.StartOptions) error {
	script, ok := h.scripts[id]
	if !ok {
		h.started = append(h.started, id)
		return nil
	}
	err := exec.Command("sh", "-c", script).Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return err
	}
	state := &container.State{Status: "exited"}
	if exit != nil {
		state.ExitCode = exit.ExitCode()
	}
	h.helpers[id] = state
	return nil
}

func (h *hostEngine) ContainerStop(_ context.Context, id string, _ container.StopOptions) error {
	h.stops = append(h.stops, id)
	if h.onStop != nil {
		h.onStop()
	}
	return nil
}

func (h *hostEngine) ContainerRemove(context.Context, string, container.RemoveOptions) error {
	return nil
}

func (h *hostEngine) ContainerLogs(context.Context, string, int) (string, error) { return "", nil }

const webStack = "services:\n  web:\n    image: x\n"

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(path string) string {
	content, err := os.ReadFile(path)
	if err != nil {
		return "(missing)"
	}
	return string(content)
}

func deployWeb(ex *Executor, compose, repo string) (string, error) {
	var log strings.Builder
	req := &takov1.DeployRequest{
		DeploymentId: "d", ServiceName: "web", Repository: repo,
		EnvVars: map[string]string{"_TAKO_COMPOSE_FILE": compose, "TOKEN": "s3cret"},
	}
	err := ex.ExecuteDeployWithCallback(context.Background(), req, func(c *takov1.DeployLogChunk) { log.WriteString(c.Message + "\n") })
	return log.String(), err
}

// #493: Compose makes "./x" absolute in the agent and Docker looks for it on the host.
func TestComposeRunsUnderAPathThatTheHostHas(t *testing.T) {
	h := newHostEngine(t)
	repo, _ := initLocalRepo(t, map[string]string{
		"compose.yml": "services:\n  web:\n    image: x\n    volumes: ['./app.conf:/app.conf']\n", "app.conf": "from the repository",
	})
	var dir string
	ex := &Executor{dockerCli: h, probeInterval: time.Millisecond, composeRunner: func(_ context.Context, d string, args []string, _ func(string)) error {
		dir = d
		if !slices.Contains(args, filepath.Join(d, "compose.yml")) {
			t.Errorf("args = %v, want the compose file in %s", args, d)
		}
		return nil
	}}
	for range 2 {
		if _, err := deployWeb(ex, webStack, repo); err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(h.hostData, "compose", "tako-app-web", "src"); dir != want {
			t.Fatalf("Compose ran in %s, want the path on the host %s", dir, want)
		}
		// What the agent wrote there is in its mounted folder.
		if got := read(filepath.Join(h.data, "compose", "tako-app-web", "src", "app.conf")); got != "from the repository" {
			t.Errorf("app.conf on the mount = %q", got)
		}
	}
}

// #493: "env_file: .env" gets the variables of the service, but no image does.
func TestComposeEnvFileGetsTheVariablesOfTheService(t *testing.T) {
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	repo, _ := initLocalRepo(t, map[string]string{"compose.yml": "services:\n  web:\n    build: .\n    env_file: .env\n"})
	var steps []string
	var envPath string
	ex := &Executor{composeRunner: func(_ context.Context, dir string, args []string, _ func(string)) error {
		envPath = filepath.Join(dir, ".env")
		step := "up"
		if args[len(args)-1] == "build" {
			step = "build"
		} else if slices.Contains(args, "--build") {
			step = "up with build"
		}
		steps = append(steps, step+": "+read(envPath))
		return nil
	}}
	if log, err := deployWeb(ex, webStack, repo); err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if want := []string{"build: (missing)", "up: TOKEN=s3cret\n"}; !slices.Equal(steps, want) {
		t.Errorf("steps = %q, want %q", steps, want)
	}
	if got := read(envPath); got != "(missing)" {
		t.Errorf("the secrets stay in the checkout: %q", got)
	}
}

func TestComposeNamesAnEnvFileThatIsNotThere(t *testing.T) {
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	ran := 0
	ex := &Executor{composeRunner: func(context.Context, string, []string, func(string)) error { ran++; return nil }}
	compose := "services:\n  web:\n    image: x\n    env_file:\n      - .env\n      - path: optional.env\n        required: false\n      - ${OTHER}\n      - path: config/app.env\n"
	log, err := deployWeb(ex, compose, "")
	if err == nil || ran != 0 || !strings.Contains(log, "config/app.env") || !strings.Contains(log, "Commit it") || strings.Contains(log, "optional.env") {
		t.Errorf("ran %d, err %v, log:\n%s", ran, err, log)
	}
}

// #493: older agents left the data of a stack in /tmp of the host.
func TestDataOfAStackMovesOutOfTmp(t *testing.T) {
	const compose = "services:\n  web:\n    build: .\n    volumes: ['./data:/data', './app.conf:/app.conf']\n"
	setup := func(t *testing.T) (*hostEngine, string, string, string) {
		h := newHostEngine(t)
		repo, _ := initLocalRepo(t, map[string]string{"compose.yml": compose, "app.conf": "repo", "data/seed": "repo"})
		old := filepath.Join(h.hostTmp, "tako-app-web", "src")
		put(t, filepath.Join(old, "data", "db"), "rows")
		put(t, filepath.Join(old, "data", "seed"), "changed")
		if err := os.MkdirAll(filepath.Join(old, "app.conf"), 0o755); err != nil { // made by Docker
			t.Fatal(err)
		}
		project := map[string]string{"com.docker.compose.project": "tako-app-web"}
		h.containers = []types.Container{
			{ID: "web-1", State: "running", Labels: project},
			{ID: "other", State: "running", Labels: map[string]string{"com.docker.compose.project": "tako-app-other"}},
		}
		return h, repo, old, filepath.Join(h.data, "compose", "tako-app-web", "src")
	}

	t.Run("once, with the stack stopped after the build", func(t *testing.T) {
		h, repo, old, now := setup(t)
		var steps []string
		ex := &Executor{dockerCli: h, probeInterval: time.Millisecond, composeRunner: func(_ context.Context, _ string, args []string, onLine func(string)) error {
			step := args[len(args)-1]
			if step != "build" {
				step = "up"
				onLine("Container tako-app-web-web-1  Recreate")
			}
			steps = append(steps, fmt.Sprintf("%s, stopped %v, db %s", step, h.stops, read(filepath.Join(now, "data", "db"))))
			return nil
		}}
		log, err := deployWeb(ex, webStack, repo)
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if want := []string{"build, stopped [], db (missing)", "up, stopped [web-1], db rows"}; !slices.Equal(steps, want) {
			t.Errorf("steps = %q, want %q", steps, want)
		}
		if got := read(filepath.Join(now, "app.conf")); got != "repo" {
			t.Errorf("app.conf = %q, want the file of the repository", got)
		}
		if got := read(filepath.Join(now, "data", "seed")); got != "repo" || !strings.Contains(log, "Warning: seed") {
			t.Errorf("seed = %q, log:\n%s", got, log)
		}
		if got := read(filepath.Join(old, "data", "db")); got != "rows" {
			t.Errorf("the original is gone: %q", got)
		}

		// What the app deletes later does not come back.
		if err := os.Remove(filepath.Join(now, "data", "db")); err != nil {
			t.Fatal(err)
		}
		if _, err := deployWeb(ex, webStack, repo); err != nil {
			t.Fatal(err)
		}
		if got := read(filepath.Join(now, "data", "db")); got != "(missing)" || len(h.stops) != 1 {
			t.Errorf("second deploy: db %q, stopped %v", got, h.stops)
		}
	})

	t.Run("not when the new stack does not start", func(t *testing.T) {
		h, repo, old, now := setup(t)
		fail := true
		ex := &Executor{dockerCli: h, probeInterval: time.Millisecond, composeRunner: func(_ context.Context, _ string, args []string, onLine func(string)) error {
			if args[len(args)-1] != "build" && fail {
				return errors.New("no such image")
			}
			return nil
		}}
		if _, err := deployWeb(ex, webStack, repo); err == nil {
			t.Fatal("expected the failure of up")
		}
		if !slices.Equal(h.started, []string{"web-1"}) {
			t.Errorf("started = %v, want the old stack back", h.started)
		}
		// The old stack writes on, so the next deploy has to take the newer data.
		put(t, filepath.Join(old, "data", "db"), "more rows")
		fail = false
		if log, err := deployWeb(ex, webStack, repo); err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := read(filepath.Join(now, "data", "db")); got != "more rows" {
			t.Errorf("db = %q", got)
		}
	})
}

// #493: the files are on the host now, so deleting the service would delete the data in them.
func TestRemovingAStackKeepsWhatItWrote(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", base)
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	runner := func(context.Context, string, []string, func(string)) error { return nil }
	repo, _ := initLocalRepo(t, map[string]string{"compose.yml": "services:\n  web:\n    image: x\n", ".gitignore": "data\n"})
	project := filepath.Join(base, "tako-app-web")
	for _, tt := range []struct{ name, repo, data string }{
		{"from Git", repo, filepath.Join(project, "src", "data", "db")},
		{"pasted", "", filepath.Join(project, "data", "db")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := deployWeb(&Executor{composeRunner: runner}, webStack, tt.repo); err != nil {
				t.Fatal(err)
			}
			put(t, tt.data, "rows")
			if handled, err := ExecuteComposeActionWithRunner(context.Background(), "tako-app-web", "remove", runner); !handled || err != nil {
				t.Fatal(handled, err)
			}
			if got := read(tt.data); got != "rows" {
				t.Errorf("db = %q", got)
			}
			if got := read(filepath.Join(project, ".env")); got != "(missing)" {
				t.Errorf("the secrets of the deleted service stay: %q", got)
			}
			if err := os.RemoveAll(project); err != nil {
				t.Fatal(err)
			}
		})
	}
}
