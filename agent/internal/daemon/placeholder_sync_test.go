package daemon

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/agent/internal/placeholder"
	"gettako.dev/tako/agent/internal/traefik"
)

func TestApplyPlaceholderSyncWritesAndClears(t *testing.T) {
	dir := t.TempDir()
	page := placeholder.New()
	file := filepath.Join(dir, traefik.PlaceholderFile)

	action := SyncPlaceholdersActionPrefix + `{"domains":["a.example.com","b.example.com"],"branding":false}`
	if err := applyPlaceholderSync(page, dir, "http://tako-agent:8088", action); err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(cfg), "Host(`a.example.com`)") || !strings.Contains(string(cfg), "Host(`b.example.com`)") {
		t.Fatalf("routes not written: %v\n%s", err, cfg)
	}
	req := httptest.NewRequest(http.MethodGet, "http://a.example.com/", nil)
	req.Header.Set("Accept", "text/html")
	w := httptest.NewRecorder()
	page.ServeHTTP(w, req)
	if strings.Contains(w.Body.String(), "Tako") {
		t.Error("branding:false must hide the credit")
	}

	// The latest list replaces the old one, so a removed domain leaves nothing behind.
	if err := applyPlaceholderSync(page, dir, "http://tako-agent:8088", SyncPlaceholdersActionPrefix+`{"domains":["b.example.com"]}`); err != nil {
		t.Fatal(err)
	}
	cfg, _ = os.ReadFile(file)
	if strings.Contains(string(cfg), "a.example.com") {
		t.Fatalf("a removed domain is still routed:\n%s", cfg)
	}

	if err := applyPlaceholderSync(page, dir, "http://tako-agent:8088", SyncPlaceholdersActionPrefix+`{"domains":[]}`); err != nil {
		t.Fatal(err)
	}
	if cfg, err = os.ReadFile(file); err != nil || strings.Contains(string(cfg), "example.com") {
		t.Fatalf("an empty list must leave no domain: %v\n%s", err, cfg)
	}

	if err := applyPlaceholderSync(page, dir, "http://tako-agent:8088", SyncPlaceholdersActionPrefix+`{"domains":["a.example.com"],"deploying":["a.example.com"]}`); err != nil {
		t.Fatal(err)
	}
	cfg, _ = os.ReadFile(file)
	if strings.Count(string(cfg), "        - tako-placeholder-deploying\n") != 2 {
		t.Fatalf("the first deployment is not named:\n%s", cfg)
	}
}

func TestApplyPlaceholderSyncRejectsBadPayload(t *testing.T) {
	if err := applyPlaceholderSync(placeholder.New(), t.TempDir(), "http://x", SyncPlaceholdersActionPrefix+"not json"); err == nil {
		t.Fatal("expected an error")
	}
}
