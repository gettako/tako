package traefik

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// After a reboot Traefik can answer before Fugu does. Nothing may pass unchecked in between, but a
// Fugu that never comes must not keep the service down. (#547)
func TestTraefikWaitsForFuguAfterAStart(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "unchecked")
	}))
	t.Cleanup(app.Close)
	backend, err := url.Parse(app.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(backend.Port())
	if err != nil {
		t.Fatal(err)
	}
	// start returns what the service answers, "" for an error of Traefik.
	start := func(t *testing.T, wait time.Duration) (answer func() string, fugu string) {
		t.Helper()
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		fugu = listener.Addr().String()
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
		before := fuguWait
		fuguWait = wait
		t.Cleanup(func() { fuguWait = before })
		dir := t.TempDir()
		protect(t, dir, Protection{"shop": false})
		if err := WriteFuguConfig(dir, "http://"+fugu); err != nil {
			t.Fatal(err)
		}
		if err := WriteDynamicConfig(dir, RouteConfig{
			ServiceName: "shop", ContainerName: backend.Hostname(), TargetPort: port,
			Domains: []string{"shop.example.com"}, EnableTLS: true,
		}); err != nil {
			t.Fatal(err)
		}
		request := startTraefik(t, dir, "shop")
		return func() string {
			resp, err := request(http.MethodGet, "", nil, "", false)
			if err != nil {
				return ""
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return ""
			}
			body, _ := io.ReadAll(resp.Body)
			return string(body)
		}, fugu
	}

	t.Run("Fugu comes late", func(t *testing.T) {
		answer, address := start(t, time.Minute)
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if got := answer(); got != "" {
				t.Fatalf("before Fugu ran: %s", got)
			}
		}
		listener, err := net.Listen("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		fugu := &httptest.Server{Listener: listener, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "checked")
		})}}
		fugu.Start()
		t.Cleanup(fugu.Close)
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			got := answer()
			if got == "checked" {
				return
			}
			if got != "" || time.Now().After(end) {
				t.Fatalf("after Fugu started: %q", got)
			}
		}
	})
	t.Run("Fugu never comes", func(t *testing.T) {
		answer, _ := start(t, 3*time.Second)
		for end := time.Now().Add(15 * time.Second); answer() != "unchecked"; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the service stays down without Fugu")
			}
		}
	})
}

// Without connections to reuse, a busy Traefik runs out of ports to Fugu and answers 502. (#635)
func TestTraefikKeepsItsConnectionsToFugu(t *testing.T) {
	const atOnce, rounds = 10, 20
	var opened atomic.Int64
	fugu := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			time.Sleep(20 * time.Millisecond) // so that the requests of a round overlap
		}
	}))
	fugu.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	fugu.Start()
	t.Cleanup(fugu.Close)
	dir := t.TempDir()
	protect(t, dir, Protection{"shop": true})
	if err := WriteFuguConfig(dir, fugu.URL); err != nil {
		t.Fatal(err)
	}
	if err := WriteDynamicConfig(dir, RouteConfig{
		ServiceName: "shop", ContainerName: "shop", TargetPort: 8080,
		Domains: []string{"shop.example.com"}, EnableTLS: true,
	}); err != nil {
		t.Fatal(err)
	}
	request := startTraefik(t, dir, "shop")
	status := func() int {
		resp, err := request(http.MethodGet, "", nil, "", false)
		if err != nil {
			return 0
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	for end := time.Now().Add(10 * time.Second); status() != http.StatusOK; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Traefik did not reach Fugu")
		}
	}
	before := opened.Load()
	for range rounds {
		var wg sync.WaitGroup
		for range atOnce {
			wg.Go(func() {
				if got := status(); got != http.StatusOK {
					t.Errorf("status %d", got)
				}
			})
		}
		wg.Wait()
	}
	// One for each request at the same time, and some room for the health check.
	if got := opened.Load() - before; got > 2*atOnce {
		t.Errorf("%d connections for %d requests, %d at a time", got, atOnce*rounds, atOnce)
	}
}

// A flood can keep Fugu from answering the health check for seconds. Requests must not go around it
// then, because whoever sends the flood would get attacks through. (gettako/fugu#3)
func TestTraefikDoesNotGoAroundABusyFugu(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "unchecked")
	}))
	t.Cleanup(app.Close)
	backend, err := url.Parse(app.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(backend.Port())
	if err != nil {
		t.Fatal(err)
	}
	var busy atomic.Bool
	fugu := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			_, _ = io.WriteString(w, "checked")
		} else if busy.Load() {
			time.Sleep(3 * time.Second)
		}
	}))
	t.Cleanup(fugu.Close)
	before := fuguWait
	fuguWait = time.Second // the way around is open soon
	t.Cleanup(func() { fuguWait = before })
	dir := t.TempDir()
	protect(t, dir, Protection{"shop": false})
	if err := WriteFuguConfig(dir, fugu.URL); err != nil {
		t.Fatal(err)
	}
	if err := WriteDynamicConfig(dir, RouteConfig{
		ServiceName: "shop", ContainerName: backend.Hostname(), TargetPort: port,
		Domains: []string{"shop.example.com"}, EnableTLS: true,
	}); err != nil {
		t.Fatal(err)
	}
	request := startTraefik(t, dir, "shop")
	answer := func() string {
		resp, err := request(http.MethodGet, "", nil, "", false)
		if err != nil {
			return err.Error()
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	for end := time.Now().Add(10 * time.Second); answer() != "checked"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Traefik did not reach Fugu")
		}
	}
	time.Sleep(2 * time.Second)
	busy.Store(true)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if got := answer(); got != "checked" {
			t.Fatalf("while Fugu is busy: %q", got)
		}
	}
}
