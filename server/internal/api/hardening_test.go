package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/security"
)

// #418: a line break in a path wrote its own lines into the Traefik file of the node.
func TestDomainPathsRefuseLineBreaks(t *testing.T) {
	for _, p := range []string{"/a\nhttp:", "/a\rb", "/a\tb", "/a\x00b", "/a\u2028b", "/a\u0085b", `/a\b`} {
		if _, _, err := normalizeDomainPaths(p, "/"); err == nil {
			t.Errorf("path %q was accepted", p)
		}
		if _, _, err := normalizeDomainPaths("/", p); err == nil {
			t.Errorf("internal path %q was accepted", p)
		}
	}
	if p, in, err := normalizeDomainPaths("/api/v1.0/", "/~user_x"); err != nil || p != "/api/v1.0" || in != "/~user_x" {
		t.Errorf("ordinary paths = %q %q %v", p, in, err)
	}
}

// #418: an application on a neighbouring subdomain could post a form with the admin's cookie.
func TestOtherSitesCannotActWithTheCookie(t *testing.T) {
	t.Setenv("TAKO_CORS_ORIGINS", "https://trusted.example.com")
	rig := newAlertRig(t)
	admin, err := rig.orch.Queries().GetUserByEmail(context.Background(), "admin@gettako.dev")
	if err != nil {
		t.Fatal(err)
	}
	rig.orch.RegisterUserSession("live-session", admin)

	// The console's proxy reaches the server under an internal name and passes the browser's headers on.
	for name, c := range map[string]struct {
		headers map[string]string
		want    int
	}{
		"form on a neighbouring subdomain":     {map[string]string{"Origin": "https://app.example.com", "Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		"another site":                         {map[string]string{"Origin": "https://evil.test", "Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		"neighbour over plain HTTP":            {map[string]string{"Origin": "http://app.example.com"}, http.StatusForbidden},
		"sandboxed frame":                      {map[string]string{"Origin": "null"}, http.StatusForbidden},
		"the console":                          {map[string]string{"Origin": "https://tako.example.com", "Sec-Fetch-Site": "same-origin"}, http.StatusCreated},
		"the console over plain HTTP":          {map[string]string{"Origin": "http://tako.example.com"}, http.StatusCreated},
		"an origin the operator allowed":       {map[string]string{"Origin": "https://trusted.example.com", "Sec-Fetch-Site": "same-site"}, http.StatusCreated},
		"a script without a browser":           {nil, http.StatusCreated},
		"a bearer token from any other origin": {map[string]string{"Origin": "https://tools.example.org", "Authorization": "Bearer live-session"}, http.StatusCreated},
	} {
		slug := strings.ReplaceAll(strings.ToLower(name), " ", "-")
		req := httptest.NewRequest(http.MethodPost, "http://tako-server:8080/api/v1/projects", strings.NewReader(`{"name":"`+name+`","slug":"`+slug+`"}`))
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("X-Forwarded-Host", "tako.example.com")
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "live-session"})
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		rig.router.ServeHTTP(w, req)
		if w.Code != c.want {
			t.Errorf("%s = %d %s, want %d", name, w.Code, w.Body, c.want)
		}
	}
}

// countingBody is an endless body that knows how much of it was read.
type countingBody struct{ read int }

func (b *countingBody) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	b.read += len(p)
	return len(p), nil
}

// #418: anyone could make the server hold a body of any size in memory.
func TestBodiesHaveALimit(t *testing.T) {
	rig := newAlertRig(t)
	send := func(path string, size int64, headers ...string) (int, int) {
		body := &countingBody{}
		req := httptest.NewRequest(http.MethodPost, path, body)
		req.ContentLength = size
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		rig.router.ServeHTTP(w, req)
		return w.Code, body.read
	}

	for _, path := range []string{"/api/v1/auth/login", "/api/v1/projects", githubWebhookPath} {
		if code, read := send(path, 1<<30, "X-Hub-Signature-256", "sha256=00"); code != http.StatusRequestEntityTooLarge || read != 0 {
			t.Errorf("%s with a declared size of 1 GB = %d after %d bytes", path, code, read)
		}
	}
	// Without a declared size, reading stops at the limit.
	if code, read := send("/api/v1/auth/login", -1); code < 400 || read > 2*maxRequestBody {
		t.Errorf("an endless login = %d after %d bytes", code, read)
	}
	if code, read := send(githubWebhookPath, -1, "X-Hub-Signature-256", "sha256=00"); code != http.StatusRequestEntityTooLarge || read > 2*maxWebhookBody {
		t.Errorf("an endless webhook = %d after %d bytes", code, read)
	}
	if code, read := send(githubWebhookPath, -1); code != http.StatusUnauthorized || read != 0 {
		t.Errorf("a webhook without a signature = %d after %d bytes", code, read)
	}
}

// #418: a code that was seen once could sign in again while its window lasted.
func TestTwoFactorCodeSignsInOnce(t *testing.T) {
	rig := newAlertRig(t)
	ctx := context.Background()
	admin, err := rig.orch.Queries().GetUserByEmail(ctx, "admin@gettako.dev")
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := security.GenerateTOTPSecret()
	enc, _ := security.Encrypt(secret)
	if err := saveUser2FA(ctx, rig.orch, admin.ID, storedUser2FA{Enabled: true, SecretEnc: enc}); err != nil {
		t.Fatal(err)
	}
	code, _ := security.GenerateTOTPCode(secret, time.Now())
	login := func() int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"admin@gettako.dev","password":"secret12345","totpCode":"`+code+`"}`))
		w := httptest.NewRecorder()
		rig.router.ServeHTTP(w, req)
		return w.Code
	}
	if got := login(); got != http.StatusOK {
		t.Fatalf("first use = %d", got)
	}
	if got := login(); got != http.StatusUnauthorized {
		t.Errorf("second use = %d, want 401", got)
	}
}
