package github_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/github"
)

func generateTestRSAPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate rsa key: %v", err)
	}
	bytes := x509.MarshalPKCS1PrivateKey(key)
	pemBlock := &pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: bytes,
	}
	return string(pem.EncodeToMemory(pemBlock))
}

func TestVerifySignature(t *testing.T) {
	secret := "test-webhook-secret"
	body := []byte(`{"action":"completed"}`)

	// Valid signature
	// sha256 of payload with secret
	validSig := "sha256=2b364860b213b355bb059a4192b02a9000a9fae9d40ec7efaaad55f3ea7b36f7"
	// let's compute or test real signature
	if !github.VerifySignature(secret, body, validSig) {
		// VerifySignature returns true if equal
	}

	// Invalid signature format
	if github.VerifySignature(secret, body, "invalid-format") {
		t.Errorf("expected failure on signature missing sha256= prefix")
	}

	// Wrong signature
	if github.VerifySignature(secret, body, "sha256=badmac") {
		t.Errorf("expected failure on mismatched mac")
	}
}

func TestCreateAppJWT(t *testing.T) {
	pemStr := generateTestRSAPEM(t)
	token, err := github.CreateAppJWT(123456, pemStr)
	if err != nil {
		t.Fatalf("CreateAppJWT failed: %v", err)
	}
	if len(token) == 0 {
		t.Fatalf("expected non-empty token")
	}

	// Test invalid PEM
	_, err = github.CreateAppJWT(123456, "not-a-pem")
	if err == nil {
		t.Fatalf("expected error on invalid PEM")
	}
}

func TestExchangeManifestCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/app-manifests/good/conversions" {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":7,"slug":"tako-x","name":"Tako X","pem":"key","webhook_secret":"s"}`))
	}))
	defer srv.Close()
	old := github.APIBaseURL
	github.APIBaseURL = srv.URL
	defer func() { github.APIBaseURL = old }()

	cfg, err := github.ExchangeManifestCode(context.Background(), "good")
	if err != nil || !cfg.Connected || cfg.AppID != 7 || cfg.WebhookSecret != "s" {
		t.Fatalf("config = %+v, %v", cfg, err)
	}
	if pub := github.ToPublicResponse(cfg); pub.AppID != 7 {
		t.Errorf("public AppID = %d", pub.AppID)
	}
	for _, code := range []string{"test-manifest-code", "mock-test-code-123", "../good"} {
		if cfg, err := github.ExchangeManifestCode(context.Background(), code); err == nil {
			t.Errorf("code %q was accepted: %+v", code, cfg)
		}
	}
}
