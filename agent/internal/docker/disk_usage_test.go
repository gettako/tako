package docker

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

func TestDiskUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/system/df") {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"LayersSize":900,
			"Containers":[{"SizeRw":3,"SizeRootFs":903},{"SizeRootFs":900}],
			"Volumes":[{"Name":"a","UsageData":{"Size":70}},{"Name":"b","UsageData":{"Size":-1}},{"Name":"c"}],
			"BuildCache":[{"ID":"x","Size":50},{"ID":"y","Size":900,"Shared":true},{"ID":"z","Size":8,"InUse":true}]}`)
	}))
	defer srv.Close()
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithVersion("1.47"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := (&Client{cli: cli}).DiskUsage(context.Background())
	if want := (DiskUsage{Images: 900, Containers: 3, Volumes: 70, BuildCache: 958, Logs: -1, Prunable: 50}); err != nil || got != want {
		t.Errorf("%+v, %v, want %+v", got, err, want)
	}
	if _, err := (*Client)(nil).DiskUsage(context.Background()); err == nil {
		t.Error("no Docker, no error")
	}
}

func TestLogSizeScript(t *testing.T) {
	root := filepath.Join(t.TempDir(), "it's docker")
	for name, size := range map[string]int{"a/a-json.log": 100, "a/a-json.log.1": 20, "b/b-json.log": 3, "b/config.v2.json": 999} {
		path := filepath.Join(root, "containers", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("sh", "-c", logSizeScript(root)).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "123" {
		t.Errorf("%q, %v", out, err)
	}
	if out, err := exec.Command("sh", "-c", logSizeScript(root+"/gone")).CombinedOutput(); err == nil {
		t.Errorf("no folder: %q", out)
	}
}
