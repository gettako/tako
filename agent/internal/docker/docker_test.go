package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
)

func TestResolveContainerNilClient(t *testing.T) {
	c := &Client{cli: nil}
	ctx := context.Background()

	name := "tako-app-tako-demo-hello"
	resolved := c.ResolveContainer(ctx, name)
	if resolved != name {
		t.Fatalf("expected %s, got %s", name, resolved)
	}

	all := c.ResolveAllContainers(ctx, name)
	if len(all) != 1 || all[0] != name {
		t.Fatalf("expected [%s], got %v", name, all)
	}

	if empty := c.ResolveAllContainers(ctx, ""); empty != nil {
		t.Fatalf("expected nil for empty name, got %v", empty)
	}
}

func TestExtractServiceSlug(t *testing.T) {
	cases := []struct {
		name     string
		fallback string
		want     string
	}{
		{"/tako-app-web-api-9c7028d1", "", "web-api"},
		{"tako-app-web-api-preview", "", "web-api"},
		{"tako-app-web-api-latest", "", "web-api"},
		{"/tako-app-simple", "", "simple"},
		{"/tako-app-ignored-12345678", "explicit-slug", "explicit-slug"},
	}
	for _, tc := range cases {
		if got := extractServiceSlug(tc.name, tc.fallback); got != tc.want {
			t.Errorf("extractServiceSlug(%q, %q) = %q, want %q", tc.name, tc.fallback, got, tc.want)
		}
	}
}

func TestStreamChunkWriterAndNilClientPaths(t *testing.T) {
	var collected strings.Builder
	w := &streamChunkWriter{onChunk: func(chunk string) { collected.WriteString(chunk) }}
	n, err := w.Write([]byte("hello "))
	if err != nil || n != 6 {
		t.Fatalf("write failed: n=%d err=%v", n, err)
	}
	_, _ = w.Write([]byte("world"))
	if collected.String() != "hello world" {
		t.Fatalf("got %q want %q", collected.String(), "hello world")
	}

	// Nil receiver / nil cli safety checks
	var nilClient *Client
	if got := nilClient.GetCachedTelemetry(); got != nil {
		t.Fatalf("expected nil telemetry for nil client")
	}
	if got, err := nilClient.UpdateCachedTelemetry(context.Background()); got != nil || err != nil {
		t.Fatalf("expected nil,nil for nil client UpdateCachedTelemetry")
	}

	c := &Client{cli: nil}
	if err := c.Close(); err != nil {
		t.Fatalf("Close with nil cli should succeed: %v", err)
	}
	if code, err := c.ExecStream(context.Background(), "c1", "echo hi", nil, nil); code != 1 || err == nil {
		t.Fatalf("expected ExecStream error with nil cli, got code=%d err=%v", code, err)
	}
	if got, err := c.CollectContainersTelemetry(context.Background()); got != nil || err != nil {
		t.Fatalf("expected nil,nil telemetry for nil cli")
	}

	// GetCachedTelemetry returns a copy
	c.cachedTelemetry = []*takov1.ContainerTelemetry{{ContainerId: "c1", ServiceSlug: "svc"}}
	snap := c.GetCachedTelemetry()
	if len(snap) != 1 || snap[0].GetContainerId() != "c1" {
		t.Fatalf("unexpected cached telemetry: %+v", snap)
	}
	snap[0] = &takov1.ContainerTelemetry{ContainerId: "mutated"}
	if c.GetCachedTelemetry()[0].GetContainerId() != "c1" {
		t.Fatalf("cached telemetry slice should be copied")
	}
}

func newTestDockerClient(t *testing.T, containers []types.Container) (*Client, *[]string, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var actions []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/containers/json"):
			_ = json.NewEncoder(w).Encode(containers)
			return
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/containers/") && strings.HasSuffix(r.URL.Path, "/json"):
			parts := strings.Split(strings.TrimSuffix(r.URL.Path, "/json"), "/")
			target := parts[len(parts)-1]
			for _, cont := range containers {
				for _, n := range cont.Names {
					if strings.TrimPrefix(n, "/") == target || cont.ID == target {
						_ = json.NewEncoder(w).Encode(types.ContainerJSON{
							ContainerJSONBase: &types.ContainerJSONBase{
								ID:   cont.ID,
								Name: n,
							},
							Config: &container.Config{Labels: cont.Labels},
						})
						return
					}
				}
			}
			http.Error(w, `{"message":"No such container"}`, http.StatusNotFound)
			return
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/restart"):
			mu.Lock()
			actions = append(actions, "restart:"+r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/logs"):
			mu.Lock()
			actions = append(actions, "logs:"+r.URL.Path)
			mu.Unlock()
			parts := strings.Split(strings.TrimSuffix(r.URL.Path, "/logs"), "/")
			target := parts[len(parts)-1]
			if target != "tako-traefik" {
				http.Error(w, `{"message":"No such container"}`, http.StatusNotFound)
				return
			}
			line := []byte("2026-04-12T10:00:00.000000000Z {\"RequestHost\":\"api.example.com\",\"RequestMethod\":\"GET\",\"RequestPath\":\"/health\",\"DownstreamStatus\":200,\"Duration\":1500000,\"RouterName\":\"my-api-secure@file\"}\n")
			var frame bytes.Buffer
			header := make([]byte, 8)
			header[0] = 1 // stdout
			binary.BigEndian.PutUint32(header[4:], uint32(len(line)))
			frame.Write(header)
			frame.Write(line)
			w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(frame.Bytes())
			return
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stop"):
			mu.Lock()
			actions = append(actions, "stop:"+r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/containers/"):
			mu.Lock()
			actions = append(actions, "remove:"+r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(srv.Close)

	cli, err := client.NewClientWithOpts(
		client.WithHost(srv.URL),
		client.WithVersion("1.45"),
	)
	if err != nil {
		t.Fatalf("failed to create test docker client: %v", err)
	}
	t.Cleanup(func() { _ = cli.Close() })

	return &Client{
		cli:         cli,
		prevMetrics: make(map[string]containerMetricSample),
	}, &actions, &mu
}

func TestResolveAllContainers_NeverMatchesForeignContainerByBareSlug(t *testing.T) {
	containers := []types.Container{
		{
			ID:      "foreign-vw-001",
			Names:   []string{"/vaultwarden"},
			State:   "running",
			Created: 200,
		},
	}

	c, actions, mu := newTestDockerClient(t, containers)
	ctx := context.Background()

	if got := c.ResolveAllContainers(ctx, "vaultwarden"); len(got) != 0 {
		t.Fatalf("expected no match for foreign container 'vaultwarden', got %v", got)
	}
	if got := c.ResolveAllContainers(ctx, "tako-app-vaultwarden"); len(got) != 0 {
		t.Fatalf("expected no match for 'tako-app-vaultwarden' against foreign 'vaultwarden', got %v", got)
	}
	if got := c.ResolveAllContainers(ctx, "tako-app-vaultwarden-a1b2c3d4"); len(got) != 0 {
		t.Fatalf("expected no fallback match against foreign 'vaultwarden', got %v", got)
	}

	// Deleting service "vaultwarden" must never stop or remove the foreign container.
	if err := c.ContainerAction(ctx, "vaultwarden", "remove"); err != nil {
		t.Fatalf("ContainerAction(remove) returned unexpected error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*actions) != 0 {
		t.Fatalf("expected zero docker stop/remove calls against foreign container, got %v", *actions)
	}
}

func TestResolveAllContainers_MatchesOnlyTakoManagedContainers(t *testing.T) {
	containers := []types.Container{
		{
			ID:      "foreign-vw-001",
			Names:   []string{"/vaultwarden"},
			State:   "running",
			Created: 500,
		},
		{
			ID:      "tako-vw-rev",
			Names:   []string{"/tako-app-vaultwarden-a1b2c3d4"},
			State:   "running",
			Created: 300,
		},
		{
			ID:      "tako-vw-legacy",
			Names:   []string{"/tako-app-vaultwarden"},
			State:   "exited",
			Created: 200,
		},
		{
			ID:      "tako-vw-labeled",
			Names:   []string{"/custom-labeled-name"},
			Labels:  map[string]string{"tako.service.name": "vaultwarden", "tako.service.id": "srv_vw"},
			State:   "running",
			Created: 400,
		},
	}

	c, _, _ := newTestDockerClient(t, containers)
	ctx := context.Background()

	got := c.ResolveAllContainers(ctx, "vaultwarden")
	if len(got) != 3 {
		t.Fatalf("expected 3 Tako-managed containers, got %v", got)
	}
	for _, name := range got {
		if name == "vaultwarden" {
			t.Fatalf("foreign container 'vaultwarden' must never be matched: %v", got)
		}
	}

	// ResolveContainer must not direct-inspect and return the foreign container either.
	resolved := c.ResolveContainer(ctx, "vaultwarden")
	if resolved == "vaultwarden" {
		t.Fatalf("ResolveContainer must not return foreign container 'vaultwarden'")
	}
	if resolved != "custom-labeled-name" {
		t.Fatalf("expected newest running Tako container 'custom-labeled-name', got %q", resolved)
	}
}

func TestResolveContainer_AllowsTakoSystemContainers(t *testing.T) {
	containers := []types.Container{
		{
			ID:      "traefik-001",
			Names:   []string{"/tako-traefik"},
			State:   "running",
			Created: 300,
		},
		{
			ID:      "foreign-001",
			Names:   []string{"/vaultwarden"},
			State:   "running",
			Created: 300,
		},
	}

	c, actions, mu := newTestDockerClient(t, containers)
	ctx := context.Background()

	if got := c.ResolveContainer(ctx, "tako-traefik"); got != "tako-traefik" {
		t.Fatalf("expected ResolveContainer('tako-traefik') to return 'tako-traefik', got %q", got)
	}
	// The engine that is about to take over gets its rules by this name.
	if got := c.ResolveContainer(ctx, "tako-fugu-crowdsec-next"); got != "tako-fugu-crowdsec-next" {
		t.Errorf("the next engine is looked for as %q", got)
	}

	logs, err := c.Logs(ctx, "tako-traefik", 100)
	if err != nil {
		t.Fatalf("expected Logs('tako-traefik') to succeed, got error: %v", err)
	}
	if !strings.Contains(logs, `"RouterName":"my-api-secure@file"`) {
		t.Fatalf("expected Traefik access log JSON in output, got %q", logs)
	}

	if err := c.ContainerAction(ctx, "tako-traefik", "restart"); err != nil {
		t.Fatalf("expected ContainerAction('tako-traefik', 'restart') to succeed, got error: %v", err)
	}

	// Foreign containers must still never be resolved directly.
	if got := c.ResolveContainer(ctx, "vaultwarden"); got == "vaultwarden" {
		t.Fatalf("expected foreign container 'vaultwarden' not to resolve directly")
	}

	mu.Lock()
	defer mu.Unlock()
	foundRestart := false
	for _, a := range *actions {
		if strings.Contains(a, "restart:") && strings.Contains(a, "/containers/tako-traefik/restart") {
			foundRestart = true
		}
	}
	if !foundRestart {
		t.Fatalf("expected restart call against /containers/tako-traefik/restart, got %v", *actions)
	}
}

func TestComposeServiceContainers(t *testing.T) {
	mk := func(name, project, service string) types.Container {
		return types.Container{Names: []string{"/" + name}, Labels: map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": service}}
	}
	all := []types.Container{
		mk("tako-app-s-app-1", "tako-app-s", "app"),
		mk("tako-app-s-pgbouncer-1", "tako-app-s", "pgbouncer"),
		mk("tako-app-other-app-1", "tako-app-other", "app"),
	}
	got := ComposeServiceContainers(all, "tako-app-s", "app")
	if len(got) != 1 || got[0] != "tako-app-s-app-1" {
		t.Fatalf("got %v", got)
	}
	if got := ComposeServiceContainers(all, "tako-app-s", "ghost"); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestContainerHealth(t *testing.T) {
	cases := map[string]string{
		"Up 3 minutes (unhealthy)":        "unhealthy",
		"Up 3 minutes (healthy)":          "healthy",
		"Up 5 seconds (health: starting)": "starting",
		"Up 3 minutes":                    "",
		"Restarting (1) 4 seconds ago":    "",
	}
	for in, want := range cases {
		if got := containerHealth(in); got != want {
			t.Errorf("containerHealth(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestComposeProjectSlug(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		want   string
	}{
		{"tako compose project", map[string]string{"com.docker.compose.project": "tako-app-my-stack"}, "my-stack"},
		{"someone else's compose project", map[string]string{"com.docker.compose.project": "blog"}, ""},
		{"no compose label", map[string]string{"tako.service.name": "web"}, ""},
		{"nil labels", nil, ""},
	}
	for _, tc := range cases {
		if got := composeProjectSlug(tc.labels); got != tc.want {
			t.Errorf("%s: composeProjectSlug = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestResolveAllContainers_LeavesServicesWithALongerName(t *testing.T) {
	labels := func(slug string) map[string]string { return map[string]string{"tako.service.name": slug} }
	containers := []types.Container{
		{ID: "1", Names: []string{"/tako-app-web-a1b2c3d4"}, Labels: labels("web"), State: "running", Created: 100},
		{ID: "2", Names: []string{"/tako-app-web-a1b2c3d4-r2"}, Labels: labels("web"), State: "running", Created: 101},
		{ID: "3", Names: []string{"/tako-app-web-api-0badcafe"}, Labels: labels("web-api"), State: "running", Created: 900},
		{ID: "4", Names: []string{"/tako-app-web-stack-db-1"}, Labels: map[string]string{"com.docker.compose.project": "tako-app-web-stack"}, State: "running", Created: 901},
	}
	c, _, _ := newTestDockerClient(t, containers)
	for name, want := range map[string]string{
		"tako-app-web":              "tako-app-web-a1b2c3d4-r2,tako-app-web-a1b2c3d4",
		"tako-app-web-a1b2c3d4":     "tako-app-web-a1b2c3d4-r2,tako-app-web-a1b2c3d4",
		"tako-app-web-ffffffff":     "tako-app-web-a1b2c3d4-r2,tako-app-web-a1b2c3d4", // a revision that is gone
		"tako-app-web-api":          "tako-app-web-api-0badcafe",
		"tako-app-web-stack":        "tako-app-web-stack-db-1",
		"tako-app-web-api-0badcafe": "tako-app-web-api-0badcafe",
	} {
		if got := strings.Join(c.ResolveAllContainers(context.Background(), name), ","); got != want {
			t.Errorf("%s resolves to %s, want %s", name, got, want)
		}
	}
}

func TestExecStreamHandsStdinToTheCommand(t *testing.T) {
	var got []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "c1/json"):
			_, _ = w.Write([]byte(`{"Id":"c1","Name":"/c1","Config":{}}`))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[{"Id":"c1","Names":["/c1"],"State":"running"}]`))
		case strings.HasSuffix(r.URL.Path, "/containers/tako-app-c1/exec"):
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"AttachStdin":true`) {
				t.Errorf("exec without stdin: %s", body)
			}
			_, _ = w.Write([]byte(`{"Id":"e1"}`))
		case strings.HasSuffix(r.URL.Path, "/exec/e1/start"):
			_, _ = io.Copy(io.Discard, r.Body)
			conn, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_, _ = conn.Write([]byte("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n"))
			got, _ = io.ReadAll(buf) // ends when the client closes its side
			_, _ = stdcopy.NewStdWriter(conn, stdcopy.Stdout).Write([]byte("read"))
		case strings.HasSuffix(r.URL.Path, "/exec/e1/json"):
			_, _ = w.Write([]byte(`{"ExitCode":0}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithVersion("1.44"))
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.Repeat([]byte("dump"), 500_000)
	var out string
	code, err := (&Client{cli: cli}).ExecStream(context.Background(), "c1", "cat >f", want, func(s string) { out += s })
	if code != 0 || err != nil || out != "read" || !bytes.Equal(got, want) {
		t.Fatalf("code %d, %v, out %q, %d of %d bytes", code, err, out, len(got), len(want))
	}
}
