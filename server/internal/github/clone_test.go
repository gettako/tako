package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRepoFullName(t *testing.T) {
	cases := map[string]string{
		"https://github.com/octopyid/app":       "octopyid/app",
		"https://github.com/Octopyid/App.git":   "Octopyid/App",
		"https://github.com/octopyid/app/":      "octopyid/app",
		"https://github.com/octopyid":           "",
		"https://github.com/a/b/tree/main":      "",
		"https://gitlab.com/octopyid/app":       "",
		"git@github.com:octopyid/app.git":       "",
		"https://x:tok@github.com/octopyid/app": "",
		"embedded-compose-manifest":             "",
	}
	for in, want := range cases {
		if got := RepoFullName(in); got != want {
			t.Errorf("RepoFullName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWithToken(t *testing.T) {
	got := WithToken("https://github.com/o/r", "ghs_abc")
	if got != "https://x-access-token:ghs_abc@github.com/o/r" {
		t.Fatalf("got %q", got)
	}
	if WithToken("https://github.com/o/r", "") != "https://github.com/o/r" {
		t.Fatal("empty token must leave the URL unchanged")
	}
}

func TestInstallationToken(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))

	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"token":"ghs_test"}`))
	}))
	defer srv.Close()
	old := APIBaseURL
	APIBaseURL = srv.URL
	defer func() { APIBaseURL = old }()

	tok, err := InstallationToken(context.Background(), 7, pemKey, 99)
	if err != nil || tok != "ghs_test" {
		t.Fatalf("token %q err %v", tok, err)
	}
	if gotPath != "/app/installations/99/access_tokens" || !strings.HasPrefix(gotAuth, "Bearer ") {
		t.Fatalf("unexpected request %q %q", gotPath, gotAuth)
	}
}
