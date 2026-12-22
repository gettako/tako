package deploy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #272
func TestDeployWritesThePortAndSSLOfEachDomain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dir)
	deploy := func(hosts string) error {
		return newTestExecutor(newFakeDockerEngine()).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "dep", ServiceId: "srv", ServiceName: "web", Image: "nginx:1", CommitHash: "abcdef12",
			Ports: []int32{8080}, Domains: []string{"app.test", "plain.test"}, EnvVars: map[string]string{"_TAKO_HOST_ROUTES": hosts},
		}, func(*takov1.DeployLogChunk) {})
	}
	if err := deploy(`{"plain.test":{"port":9090,"plain":true}}`); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "web.yml"))
	for _, want := range []string{"web-port9090-preview:\n      rule: \"Host(`plain.test`)\"", ":9090\"", ":8080\"", "web-secure:\n      rule: \"Host(`app.test`)\""} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %q in:\n%s", want, raw)
		}
	}
	if err := deploy(`{broken`); err == nil {
		t.Error("unreadable domain settings were ignored")
	}
}
