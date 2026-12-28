package docker

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

func TestDiagnose(t *testing.T) {
	reach := diagnosticsReach
	t.Cleanup(func() { diagnosticsReach = reach })
	open, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	diagnosticsReach = []string{open.Addr().String(), closed.Addr().String()}

	const secret = "hunter2"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			t.Errorf("%s %s changes something", r.Method, r.URL.Path)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			_ = json.NewEncoder(w).Encode(map[string]any{"ServerVersion": "29.1.0", "Driver": "overlay2", "HttpProxy": "http://me:" + secret + "@proxy", "Labels": []string{secret}})
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"Names": []string{"/tako-app-web-c0ffee11"}, "State": "exited", "Status": "Exited (1) 5 minutes ago", "Command": "run --password " + secret, "Image": "u:" + secret + "@r/i", "Labels": map[string]string{"x": secret}},
				{"Names": []string{"/shop"}, "State": "running", "Status": "Up 2 hours", "Labels": map[string]string{"com.docker.compose.project": "tako-app-shop"}},
				{"Names": []string{"/their-" + secret}, "State": "running", "Status": "Up 2 hours"},
			})
		default:
			t.Errorf("asked for %s", r.URL.Path)
		}
	}))
	cli, err := client.NewClientWithOpts(client.WithHost(srv.URL), client.WithVersion("1.45"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{cli: cli}
	got := c.Diagnose(t.Context())
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), secret) {
		t.Errorf("a secret is in %s", raw)
	}
	want := []ContainerState{{"tako-app-web-c0ffee11", "exited", "Exited (1) 5 minutes ago"}, {"shop", "running", "Up 2 hours"}}
	if got.Docker != "29.1.0" || got.Storage != "overlay2" || got.DockerError != "" || got.Others != 1 || len(got.Containers) != 2 || got.Containers[0] != want[0] || got.Containers[1] != want[1] {
		t.Errorf("got %s", raw)
	}
	if got.DiskTotalMB == 0 || got.MemoryTotalMB == 0 {
		t.Errorf("no disk or memory in %s", raw)
	}
	if got.Checks[0].Error != "" || !strings.Contains(got.Checks[1].Error, "refused") {
		t.Errorf("checks %+v", got.Checks)
	}

	srv.Close()
	if got := c.Diagnose(t.Context()); got.DockerError == "" || got.DiskTotalMB == 0 {
		t.Errorf("without Docker: %+v", got)
	}
	if got := (*Client)(nil).Diagnose(t.Context()); got.DockerError == "" {
		t.Errorf("without a client: %+v", got)
	}
}
