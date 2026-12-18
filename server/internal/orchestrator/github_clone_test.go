package orchestrator_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/github"
	"gettako.dev/tako/internal/store/db"
)

func TestAuthenticatedCloneURL(t *testing.T) {
	o, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()

	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))

	var mintedFor string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mintedFor = r.URL.Path
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"token":"ghs_secret"}`))
	}))
	defer srv.Close()
	old := github.APIBaseURL
	github.APIBaseURL = srv.URL
	defer func() { github.APIBaseURL = old }()

	set := func(key string, v any) {
		b, _ := json.Marshal(v)
		if _, err := o.Queries().SetSetting(ctx, db.SetSettingParams{Key: key, Value: string(b)}); err != nil {
			t.Fatal(err)
		}
	}

	// No GitHub App connected: the URL is untouched.
	if got := o.AuthenticatedCloneURL(ctx, "https://github.com/octopyid/private"); got != "https://github.com/octopyid/private" {
		t.Fatalf("disconnected app changed the URL: %q", got)
	}

	set("github_app_config", map[string]any{"appId": 7, "connected": true, "privateKey": pemKey})
	set("synced_repos", []map[string]any{{"fullName": "octopyid/private", "installationId": 42}})

	got := o.AuthenticatedCloneURL(ctx, "https://github.com/OctopyID/Private.git")
	if got != "https://x-access-token:ghs_secret@github.com/OctopyID/Private.git" {
		t.Fatalf("private repo URL = %q", got)
	}
	if mintedFor != "/app/installations/42/access_tokens" {
		t.Fatalf("token minted for %q", mintedFor)
	}

	// A repo the app cannot see, and non-GitHub sources, stay untouched.
	for _, u := range []string{"https://github.com/someone/else", "https://gitlab.com/octopyid/private", "embedded-compose-manifest"} {
		if got := o.AuthenticatedCloneURL(ctx, u); got != u {
			t.Errorf("%q was rewritten to %q", u, got)
		}
	}
}
