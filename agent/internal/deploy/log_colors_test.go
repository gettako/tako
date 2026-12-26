package deploy

import (
	"context"
	"slices"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #496: the log of a deployment showed the color codes of the build.
func TestDeployLogHasNoTerminalCodes(t *testing.T) {
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	ex := &Executor{composeRunner: func(_ context.Context, _ string, _ []string, onLine func(string)) error {
		for _, line := range []string{
			"\x1b[0m\x1b[91mcomposer install", "\x1b[0m", "\x1b[38;5;208m[1/2]\x1b[0m a[0] = 1m",
			"\x1b]8;;https://example.com\x07link\x1b]8;;\x07",
		} {
			onLine(line)
		}
		return nil
	}}
	var got []string
	err := ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
		DeploymentId: "d", ServiceName: "web", EnvVars: map[string]string{"_TAKO_COMPOSE_FILE": "services:\n  web:\n    image: x\n"},
	}, func(c *takov1.DeployLogChunk) {
		if c.Step == "Deploy" {
			got = append(got, c.Message)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"composer install", "[1/2] a[0] = 1m", "link"}; !slices.Equal(got[len(got)-len(want):], want) {
		t.Errorf("log = %q, want it to end with %q", got, want)
	}
}
