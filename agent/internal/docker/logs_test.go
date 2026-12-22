package docker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
)

func TestLogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case strings.HasSuffix(path, "/containers/json"):
			list := []map[string]any{}
			for service, state := range map[string]string{"web": "running", "tty": "running", "job": "exited"} {
				if state != "running" && r.URL.Query().Get("all") != "1" {
					continue
				}
				list = append(list, map[string]any{
					"Id": service, "Names": []string{"/" + service}, "State": state,
					"Labels": map[string]string{"com.docker.compose.project": "tako-app-shop", "com.docker.compose.service": service},
				})
			}
			_ = json.NewEncoder(w).Encode(list)
		case strings.HasSuffix(path, "/logs"):
			if r.URL.Query().Get("tail") != "20" {
				t.Errorf("tail = %q", r.URL.Query().Get("tail"))
			}
			if strings.HasSuffix(path, "/tty/logs") {
				_, _ = io.WriteString(w, "from a tty\n")
				return
			}
			_, _ = io.WriteString(stdcopy.NewStdWriter(w, stdcopy.Stdout), "out\n")
			_, _ = io.WriteString(stdcopy.NewStdWriter(w, stdcopy.Stderr), "err\n")
		case strings.HasSuffix(path, "/json"):
			_ = json.NewEncoder(w).Encode(map[string]any{"Config": map[string]any{"Tty": strings.HasSuffix(path, "/tty/json")}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithVersion("1.44"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{cli: cli}

	for target, want := range map[string]string{
		"compose:shop/web": "out\n\nerr\n",
		"compose:shop/tty": "from a tty\n",
		"compose:shop/job": "out\n\nerr\n", // exited
	} {
		if got, err := c.Logs(context.Background(), target, 20); err != nil || got != want {
			t.Errorf("%s: %q, %v", target, got, err)
		}
	}
	if _, err := c.Logs(context.Background(), "compose:shop/gone", 20); err == nil {
		t.Error("a service without a container has no log")
	}
}
