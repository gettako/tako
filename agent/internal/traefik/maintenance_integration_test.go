package traefik

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/placeholder"
	"golang.org/x/crypto/bcrypt"
)

func TestMaintenanceWithTraefik(t *testing.T) {
	const host = "shop.example.com"
	const service = "shop"
	token := strings.Repeat("a", 32) + "." + strings.Repeat("b", 43)
	value := strings.Repeat("a", 32) + "." + strings.Repeat("c", 43)
	gate := httptest.NewServer(placeholder.New().WithMaintenanceAccess(func(_ context.Context, slug, domain, credential string, redeem bool) (string, time.Time, error) {
		if slug == service && domain == host && (redeem && credential == token || !redeem && credential == value) {
			return value, time.Now().Add(time.Hour), nil
		}
		return "", time.Time{}, nil
	}))
	t.Cleanup(gate.Close)
	t.Setenv("TAKO_PLACEHOLDER_URL", gate.URL)
	fugu := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			return
		}
		if r.Header.Get("X-Fugu-Service") != service ||
			strings.Contains(r.Header.Get("Cookie"), value) || r.Header.Get(placeholder.MaintenanceLinkHeader) != "" {
			http.Error(w, "unexpected request headers", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, "checked by Fugu fixture")
	}))
	t.Cleanup(fugu.Close)

	dir := t.TempDir()
	protect(t, dir, Protection{service: true})
	if err := WriteFuguConfig(dir, fugu.URL); err != nil {
		t.Fatal(err)
	}
	password, err := bcrypt.GenerateFromPassword([]byte("preview"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteDynamicConfig(dir, RouteConfig{
		ServiceName: service, Domains: []string{host}, TargetPort: 8080,
		EnableTLS: true, MaintenanceMode: true,
		Auth: DomainAuth{host: {"admin:" + string(password)}},
	}); err != nil {
		t.Fatal(err)
	}
	request := startTraefik(t, dir, service)
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := request(http.MethodGet, "", nil, "", false)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusServiceUnavailable {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("Traefik did not serve the maintenance page")
		}
		time.Sleep(50 * time.Millisecond)
	}
	exchange, err := request(http.MethodPost, "", nil, token, false)
	if err != nil {
		t.Fatal(err)
	}
	exchange.Body.Close()
	cookies := exchange.Cookies()
	if exchange.StatusCode != http.StatusSeeOther || len(cookies) != 1 || exchange.Header.Get("Location") != "/" {
		t.Fatalf("exchange = %d, location = %q, cookies = %d", exchange.StatusCode, exchange.Header.Get("Location"), len(cookies))
	}
	for _, tc := range []struct {
		name     string
		password bool
		status   int
	}{
		{"password still required", false, http.StatusUnauthorized},
		{"Fugu sees authorized requests", true, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := request(http.MethodGet, "", cookies[0], "", tc.password)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.status || tc.password && string(body) != "checked by Fugu fixture" {
				t.Fatalf("got %d %s", resp.StatusCode, body)
			}
		})
	}
}

type traefikRequest func(method, query string, cookie *http.Cookie, link string, password bool) (*http.Response, error)

// startTraefik serves the routes of dir and returns a function that asks for shop.example.com.
func startTraefik(t *testing.T, dir, service string) traefikRequest {
	t.Helper()
	traefik := os.Getenv("TAKO_TEST_TRAEFIK")
	if traefik == "" {
		t.Skip("set TAKO_TEST_TRAEFIK to a Traefik binary")
	}
	path := filepath.Join(dir, service+".yml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.ReplaceAll(raw, []byte("tls:\n        certResolver: letsencrypt"), []byte("tls: {}")), 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(t.TempDir(), "traefik.log"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, traefik, "--entrypoints.web.address=127.0.0.1:0",
		"--entrypoints.websecure.address="+address, "--providers.file.directory="+dir)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		log.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = log.Close()
		if t.Failed() {
			if raw, err := os.ReadFile(log.Name()); err == nil {
				t.Logf("Traefik log:\n%s", raw)
			}
		}
	})
	client := &http.Client{
		Timeout:       time.Second,
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, // Local Traefik fixture uses its own certificate.
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(method, query string, cookie *http.Cookie, link string, password bool) (*http.Response, error) {
		req, err := http.NewRequest(method, "https://"+address+"/"+query, nil)
		if err != nil {
			return nil, err
		}
		req.Host = "shop.example.com"
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if link != "" {
			req.Header.Set("Origin", "https://"+req.Host)
			req.Header.Set(placeholder.MaintenanceLinkHeader, link)
		}
		if password {
			req.SetBasicAuth("admin", "preview")
		}
		return client.Do(req)
	}
}

// An application may redirect its health check to its public address, which answers 503 while the
// service is in maintenance. That must not take the container out of the route of a preview.
func TestMaintenancePreviewReachesAServiceThatRedirectsItsHealthCheck(t *testing.T) {
	maintenance := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(maintenance.Close)
	checked := make(chan struct{}, 10)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/up" {
			http.Redirect(w, r, maintenance.URL, http.StatusFound)
			select {
			case checked <- struct{}{}:
			default:
			}
			return
		}
		_, _ = io.WriteString(w, "the application")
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
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(gate.Close)
	t.Setenv("TAKO_PLACEHOLDER_URL", gate.URL)
	dir := t.TempDir()
	if err := WriteDynamicConfig(dir, RouteConfig{
		ServiceName: "shop", ContainerName: backend.Hostname(), TargetPort: port,
		Domains: []string{"shop.example.com"}, EnableTLS: true, MaintenanceMode: true,
		HealthCheckPath: "/up", HealthCheckInterval: 1,
	}); err != nil {
		t.Fatal(err)
	}
	request := startTraefik(t, dir, "shop")
	for range 3 {
		select {
		case <-checked:
		case <-time.After(10 * time.Second):
			t.Fatal("Traefik did not check the application")
		}
	}
	resp, err := request(http.MethodGet, "", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusOK || string(body) != "the application" {
		t.Fatalf("got %d %s", resp.StatusCode, body)
	}
}
