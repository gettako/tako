package deploy

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestComposeLogLimits(t *testing.T) {
	const file = `x-log: &log
  logging: {driver: local}
services:
  web: {image: a}
  empty:
  own: {image: b, logging: {driver: journald}}
  shared: {image: c, <<: *log}
  other: {extends: {file: base.yml, service: x}}
`
	limits := composeLogLimits([]byte(file))
	names := composeServiceNames(limits)
	if len(names) != 2 || !names["web"] || !names["empty"] {
		t.Errorf("limits for %v:\n%s", names, limits)
	}
	for _, none := range []string{"services: {own: {logging: {driver: none}}}", "services: {", ""} {
		if got := composeLogLimits([]byte(none)); got != nil {
			t.Errorf("%q: %s", none, got)
		}
	}
}

func TestAStackIsDeployedWithLogLimits(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", base)
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	var up []string
	ex := &Executor{composeRunner: func(_ context.Context, _ string, args []string, _ func(string)) error {
		if slices.Contains(args, "up") {
			up = args
		}
		return nil
	}}
	deploy := func(compose string) {
		t.Helper()
		if err := ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "d", ServiceName: "logs", EnvVars: map[string]string{"_TAKO_COMPOSE_FILE": compose},
		}, func(*takov1.DeployLogChunk) {}); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(base, "tako-app-logs")
	stack, limits := filepath.Join(dir, "compose.yml"), filepath.Join(dir, "log-limits.yml")

	deploy("services:\n  web:\n    image: web\n  own:\n    image: web\n    logging: {driver: local}\n")
	i := slices.Index(up, stack)
	if i < 0 || len(up) < i+3 || up[i+1] != "-f" || up[i+2] != limits {
		t.Fatalf("the limits come after the file of the stack: %v", up)
	}
	if _, err := exec.LookPath("docker"); err == nil {
		// What Compose itself makes of the two files.
		out, err := exec.Command("docker", "compose", "-f", stack, "-f", limits, "config", "--format", "json").Output()
		if err != nil {
			t.Skipf("no docker compose: %v", err)
		}
		var got struct {
			Services map[string]struct {
				Logging struct {
					Driver  string
					Options map[string]string
				}
			}
		}
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		if web := got.Services["web"].Logging; web.Driver != "json-file" || web.Options["max-size"] != "50m" || web.Options["max-file"] != "3" {
			t.Errorf("web: %+v", web)
		}
		if own := got.Services["own"].Logging; own.Driver != "local" || len(own.Options) != 0 {
			t.Errorf("own: %+v", own)
		}
	}

	deploy("services:\n  own:\n    image: web\n    logging: {driver: local}\n")
	if slices.Contains(up, limits) {
		t.Errorf("nothing to limit: %v", up)
	}
	if _, err := os.Stat(stack); err != nil {
		t.Error(err)
	}
}
