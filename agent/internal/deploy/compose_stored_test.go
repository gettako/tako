package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
)

// #499: the paths of a stored compose file started one folder above the checkout.
func TestAStoredComposeFileFindsTheFilesOfTheRepository(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", base)
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	repo, _ := initLocalRepo(t, map[string]string{"Dockerfile": "FROM x\n", "app.env": "A=1\n"})
	project := filepath.Join(base, "tako-app-web")
	src := filepath.Join(project, "src")
	for _, tt := range []struct{ name, repo, compose, start string }{
		{"with a repository", repo, "services:\n  web:\n    build: .\n    env_file: [app.env, .env]\n", src},
		{"pasted", "", webStack, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := ""
			ex := &Executor{composeRunner: func(_ context.Context, _ string, args []string, _ func(string)) error {
				start := ""
				if i := slices.Index(args, "--project-directory"); i >= 0 {
					start = args[i+1]
				}
				if start != tt.start || !slices.Contains(args, filepath.Join(project, "compose.yml")) {
					t.Errorf("args = %v, want paths to start in %q", args, tt.start)
				}
				env = read(filepath.Join(src, ".env"))
				return nil
			}}
			if log, err := deployWeb(ex, tt.compose, tt.repo); err != nil {
				t.Fatalf("%v\n%s", err, log)
			}
			if tt.repo != "" && env != "TOKEN=s3cret\n" {
				t.Errorf(".env next to the source = %q", env)
			}
		})
	}
}

// #499: what such a stack wrote next to its stored file has to be where it looks now.
func TestDataNextToAStoredComposeFileMovesIntoTheCheckout(t *testing.T) {
	setup := func(t *testing.T, workingDir string) (h *hostEngine, repo, project string) {
		h = newHostEngine(t)
		repo, _ = initLocalRepo(t, map[string]string{"Dockerfile": "FROM x\n", "conf/app.conf": "repo"})
		project = filepath.Join(h.data, "compose", "tako-app-web")
		put(t, filepath.Join(project, "data", "db"), "rows")
		put(t, filepath.Join(project, "conf", "app.conf"), "beside")
		put(t, filepath.Join(project, "conf", "local"), "written")
		put(t, filepath.Join(project, movedMarker), "")
		h.containers = []types.Container{{ID: "web-1", State: "running", Labels: map[string]string{
			"com.docker.compose.project": "tako-app-web", "com.docker.compose.project.working_dir": workingDir,
		}}}
		return h, repo, project
	}
	runner := func(up func(onLine func(string)) error) ComposeCommandRunner {
		return func(_ context.Context, _ string, args []string, onLine func(string)) error {
			if args[len(args)-1] == "build" {
				return nil
			}
			return up(onLine)
		}
	}
	const compose = "services:\n  web:\n    build: .\n    volumes: ['./data:/data']\n"

	t.Run("with the stack stopped", func(t *testing.T) {
		h, repo, project := setup(t, "/tmp/tako-compose/tako-app-web")
		seen := ""
		h.onStop = func() { put(t, filepath.Join(project, "src", "data", "db"), "stale") } // from an earlier time
		ex := &Executor{dockerCli: h, probeInterval: time.Millisecond, composeRunner: runner(func(onLine func(string)) error {
			seen = read(filepath.Join(project, "src", "data", "db")) + ", stopped " + strings.Join(h.stops, " ")
			onLine("Container tako-app-web-web-1  Recreate")
			return nil
		})}
		log, err := deployWeb(ex, compose, repo)
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if seen != "rows, stopped web-1" {
			t.Errorf("the new stack started with %q", seen)
		}
		for path, want := range map[string]string{"src/conf/app.conf": "repo", "src/conf/local": "written", "conf/app.conf": "beside", "data/db": "stale"} {
			if got := read(filepath.Join(project, path)); got != want {
				t.Errorf("%s = %q, want %q", path, got, want)
			}
		}
		if !strings.Contains(log, "Warning: app.conf") {
			t.Errorf("no warning about the file that lost:\n%s", log)
		}
	})

	t.Run("back when the new stack does not start", func(t *testing.T) {
		h, repo, project := setup(t, "/tmp/tako-compose/tako-app-web")
		ex := &Executor{dockerCli: h, probeInterval: time.Millisecond, composeRunner: runner(func(func(string)) error { return errors.New("no such image") })}
		if _, err := deployWeb(ex, compose, repo); err == nil {
			t.Fatal("expected the failure of up")
		}
		if got := read(filepath.Join(project, "data", "db")); got != "rows" || !slices.Equal(h.started, []string{"web-1"}) {
			t.Errorf("db = %q, started %v, want the old stack back on its data", got, h.started)
		}
		if got := read(filepath.Join(project, "conf", "local")); got != "written" {
			t.Errorf("local = %q", got)
		}
	})

	t.Run("not when it runs from the checkout", func(t *testing.T) {
		h, repo, project := setup(t, "/opt/tako/data/agent/compose/tako-app-web/src")
		ex := &Executor{dockerCli: h, probeInterval: time.Millisecond, composeRunner: runner(func(func(string)) error { return nil })}
		if log, err := deployWeb(ex, compose, repo); err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := read(filepath.Join(project, "src", "data", "db")); got != "(missing)" || len(h.stops) != 0 {
			t.Errorf("db = %q, stopped %v", got, h.stops)
		}
	})
}
