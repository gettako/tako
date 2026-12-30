package docker

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

func TestDiskUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	if want := (DiskUsage{Images: 900, Containers: 3, Volumes: 70, BuildCache: 958, Prunable: 50}); err != nil || got != want {
		t.Errorf("%+v, %v, want %+v", got, err, want)
	}
	if _, err := (*Client)(nil).DiskUsage(context.Background()); err == nil {
		t.Error("no Docker, no error")
	}
}
