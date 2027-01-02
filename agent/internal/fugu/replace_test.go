package fugu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/traefik"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
)

// Another Fugu starts beside the old one, and Traefik uses it before the old one stops. (#728)
func TestTheOldFuguRunsUntilTheNewOneAnswers(t *testing.T) {
	const ip = "127.0.0.28"
	listener, err := net.Listen("tcp", ip+":8480")
	if err != nil {
		t.Skip(err)
	}
	fugu := &httptest.Server{Listener: listener, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})}}
	fugu.Start()
	t.Cleanup(fugu.Close)

	dynamic := t.TempDir()
	config := func() string {
		raw, _ := os.ReadFile(filepath.Join(dynamic, traefik.FuguFile))
		_, url, _ := strings.Cut(string(raw), `- url: "`)
		url, _, _ = strings.Cut(url, `"`)
		return url
	}
	var mu sync.Mutex
	var steps, aliases []string
	starts := true
	names := map[string]bool{"tako-fugu": true}
	docker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, path, _ := strings.Cut(r.URL.Path, "/v1.47")
		parts := strings.Split(strings.Trim(path, "/"), "/")
		name := parts[min(1, len(parts)-1)]
		missing := func() {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"not here"}`)
		}
		switch {
		case parts[0] == "images":
			_, _ = io.WriteString(w, `{"Id":"sha256:new"}`)
		case path == "/containers/create":
			var body struct{ NetworkingConfig network.NetworkingConfig }
			_ = json.NewDecoder(r.Body).Decode(&body)
			aliases = body.NetworkingConfig.EndpointsConfig[networkName].Aliases
			name = r.URL.Query().Get("name")
			names[name] = true
			steps = append(steps, "create "+name)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"Id":"new"}`)
		case !names[name]:
			missing()
		case r.Method == http.MethodDelete:
			delete(names, name)
			steps = append(steps, "remove "+name)
			w.WriteHeader(http.StatusNoContent)
		case parts[2] == "json":
			status := "running"
			if !starts && name != "tako-fugu" {
				status = "exited"
			}
			_, _ = fmt.Fprintf(w, `{"Id":"c","State":{"Running":true,"Status":%q},"Config":{"Labels":{"tako.fugu.spec":"old"}},"NetworkSettings":{"Networks":{%q:{"IPAddress":%q}}}}`, status, networkName, ip)
		case parts[2] == "archive":
			steps = append(steps, "policy "+name)
		case parts[2] == "logs":
		case parts[2] == "stop":
			if url := config(); len(aliases) != 1 || url != "http://"+aliases[0]+":8480" {
				t.Errorf("the old one stops while Traefik uses %q, the new one is %q", url, aliases)
			}
			steps = append(steps, "stop "+name)
			w.WriteHeader(http.StatusNoContent)
		case parts[2] == "rename":
			delete(names, name)
			names[r.URL.Query().Get("name")] = true
			steps = append(steps, "rename "+name)
			w.WriteHeader(http.StatusNoContent)
		case parts[2] == "start":
			steps = append(steps, "start "+name)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected: %s %s", r.Method, path)
			missing()
		}
	}))
	t.Cleanup(docker.Close)
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+docker.Listener.Addr().String()), client.WithVersion("1.47"))
	if err != nil {
		t.Fatal(err)
	}
	before := traefikReads
	traefikReads = 0
	t.Cleanup(func() { traefikReads = before })
	m := New(cli, nil, t.TempDir(), dynamic)
	if err := traefik.WriteFuguConfig(dynamic, "http://tako-fugu:8480"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.stateDir, "policy.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	change := func(want ...string) error {
		t.Helper()
		steps = nil
		err := m.runProxy(t.Context(), Request{Image: "ghcr.io/gettako/fugu:new", Policy: json.RawMessage(`{"revision":2}`)}, "key")
		if !slices.Equal(steps, want) {
			t.Errorf("steps %q", steps)
		}
		if url := config(); url != "http://tako-fugu:8480" {
			t.Errorf("Traefik uses %s", url)
		}
		return err
	}

	starts = false
	if err := change("create tako-fugu-next", "policy tako-fugu-next", "start tako-fugu-next",
		"policy tako-fugu", "remove tako-fugu-next"); err == nil {
		t.Error("a Fugu that does not start took over")
	}
	starts = true
	// What an agent that stopped in the middle left behind.
	names["tako-fugu-next"] = true
	if err := change("remove tako-fugu-next", "create tako-fugu-next", "policy tako-fugu-next", "start tako-fugu-next",
		"stop tako-fugu", "remove tako-fugu", "rename tako-fugu-next"); err != nil {
		t.Error(err)
	}
}

// Runs the real image in TAKO_FUGU_TEST_IMAGE behind a real Traefik. Without CrowdSec, because a rule
// of the policy is enough to see whether a request was checked. Traefik mounts a directory of TMPDIR.
func TestAnotherFuguLosesNoRequestWithDocker(t *testing.T) {
	img := os.Getenv("TAKO_FUGU_TEST_IMAGE")
	if img == "" {
		t.Skip("no image given")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		t.Fatal(err)
	}
	const gateway, app = "tako-fugu-test-traefik", "tako-fugu-test-app"
	for _, name := range []string{proxyName, gateway, app} {
		if _, err := cli.ContainerInspect(ctx, name); !client.IsErrNotFound(err) {
			t.Fatalf("%s exists on this machine", name)
		}
	}
	if _, err := cli.NetworkInspect(ctx, networkName, network.InspectOptions{}); client.IsErrNotFound(err) {
		if _, err := cli.NetworkCreate(ctx, networkName, network.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cli.NetworkRemove(context.Background(), networkName) })
	}
	dynamic := t.TempDir()
	if err := os.Chmod(dynamic, 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(cli, nil, t.TempDir(), dynamic)
	t.Cleanup(func() {
		_ = m.discard(context.Background(), proxyName, nextProxy, gateway, app)
		_ = cli.VolumeRemove(context.Background(), proxyVolume, true)
	})
	run := func(name, image string, cmd []string, host *container.HostConfig) {
		t.Helper()
		if err := m.pull(ctx, image); err != nil {
			t.Fatal(err)
		}
		spec := container.Config{Image: image, Cmd: cmd, ExposedPorts: nat.PortSet{"80/tcp": {}}}
		if err := m.create(ctx, name, spec, host, nil); err != nil {
			t.Fatal(err)
		}
	}
	// A key of its own makes it another container.
	fugu := func(key string) {
		t.Helper()
		req := Request{Image: img, Policy: json.RawMessage(`{"revision":1,"services":{"shop":{"mode":"block"}},
			"rules":[{"id":"01A","action":"deny","any":[[{"field":"path","is":"equal","values":["/refused"]}]]}]}`)}
		if err := m.runProxy(ctx, req, key); err != nil {
			t.Fatal(err)
		}
	}
	route := func(domains ...string) {
		t.Helper()
		if err := traefik.WriteDynamicConfig(dynamic, traefik.RouteConfig{ServiceName: "shop", ContainerNames: []string{app}, TargetPort: 80, Domains: domains}); err != nil {
			t.Fatal(err)
		}
	}
	run(app, "traefik/whoami:v1.11.0", nil, &container.HostConfig{})
	fugu("one")
	if err := traefik.WriteFuguConfig(dynamic, "http://"+proxyName+":8480"); err != nil {
		t.Fatal(err)
	}
	if err := traefik.SetProtection(dynamic, traefik.Protection{"shop": false}); err != nil {
		t.Fatal(err)
	}
	route("shop.test")
	run(gateway, "traefik:v3.8.3", []string{"--entrypoints.web.address=:80", "--providers.file.directory=/dynamic", "--providers.file.watch=true"},
		&container.HostConfig{Binds: []string{dynamic + ":/dynamic:ro"}, PortBindings: nat.PortMap{"80/tcp": {{HostIP: "127.0.0.1"}}}})
	info, err := cli.ContainerInspect(ctx, gateway)
	if err != nil {
		t.Fatal(err)
	}
	address := "http://127.0.0.1:" + info.NetworkSettings.Ports["80/tcp"][0].HostPort
	get := func(path string) int {
		r, _ := http.NewRequest(http.MethodGet, address+path, nil)
		r.Host = "shop.test"
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			return 0
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		return res.StatusCode
	}
	for end := time.Now().Add(20 * time.Second); get("/") != 200 || get("/refused") != 403; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("Traefik answers %d and %d", get("/"), get("/refused"))
		}
	}

	route("shop.test", "www.shop.test")
	time.Sleep(4 * time.Second)
	stop, counted := make(chan struct{}), make(chan map[string]int)
	go func() {
		n := map[string]int{}
		for {
			select {
			case <-stop:
				counted <- n
				return
			case <-time.After(20 * time.Millisecond):
				for _, path := range []string{"/", "/refused"} {
					n[fmt.Sprint(path, " ", get(path))]++
				}
			}
		}
	}()
	fugu("two")
	time.Sleep(4 * time.Second)
	close(stop)
	n := <-counted
	t.Log(n)
	if len(n) != 2 || n["/ 200"] == 0 || n["/refused 403"] == 0 {
		t.Errorf("while another Fugu took over: %v", n)
	}
}
