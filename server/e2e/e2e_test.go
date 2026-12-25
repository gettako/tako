//go:build e2e

// Package e2e boots the real tako-server binary (HTTP + gRPC) against a temp
// SQLite database and drives it through its public interfaces only, the way
// the console and a worker agent do. Run: go test -tags e2e ./e2e/...
//
// Set TAKO_E2E_BASE_URL (and TAKO_E2E_ADMIN_EMAIL/PASSWORD,
// TAKO_E2E_GRPC_ADDR) to run the same suite against an already deployed
// cluster, e.g. the Incus master (see e2e/incus.sh).
package e2e

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/security"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

type env struct {
	base, email, password, grpcAddr string
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

func setup(t *testing.T) env {
	t.Helper()
	return setupWithEnv(t)
}

func setupWithEnv(t *testing.T, extraEnv ...string) env {
	t.Helper()
	if base := os.Getenv("TAKO_E2E_BASE_URL"); base != "" {
		return env{
			base:     strings.TrimRight(base, "/"),
			email:    os.Getenv("TAKO_E2E_ADMIN_EMAIL"),
			password: os.Getenv("TAKO_E2E_ADMIN_PASSWORD"),
			grpcAddr: os.Getenv("TAKO_E2E_GRPC_ADDR"),
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "tako-server")
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/server").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	e := env{email: "e2e@gettako.dev", password: "e2e-password-123"}
	httpPort, grpcPort := freePort(t), freePort(t)
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"TAKO_HTTP_PORT="+httpPort, "TAKO_GRPC_PORT="+grpcPort,
		"TAKO_DB_PATH="+filepath.Join(dir, "tako.db"),
		"TAKO_INITIAL_ADMIN_EMAIL="+e.email, "TAKO_INITIAL_ADMIN_PASSWORD="+e.password,
		"TAKO_ENV=test", "TAKO_AUTH_SECRET=e2e-only-secret",
	)
	cmd.Env = append(cmd.Env, extraEnv...)
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			_ = cmd.Process.Kill()
		}
		if t.Failed() {
			t.Logf("server logs:\n%s", logs.String())
		}
	})
	e.base = "http://127.0.0.1:" + httpPort
	e.grpcAddr = "127.0.0.1:" + grpcPort
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if r, err := http.Get(e.base + "/health"); err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return e
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("server did not become healthy\n%s", logs.String())
	return e
}

type client struct {
	t     *testing.T
	base  string
	token string
	ip    string // spoofed client IP (X-Forwarded-For), as when behind Traefik/Incus
}

func (c *client) do(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.ip != "" {
		req.Header.Set("X-Forwarded-For", c.ip)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (c *client) expect(want int, method, path string, body any) []byte {
	c.t.Helper()
	code, b := c.do(method, path, body)
	if code != want {
		c.t.Fatalf("%s %s: got %d want %d: %s", method, path, code, want, b)
	}
	return b
}

func TestE2E(t *testing.T) {
	e := setup(t)
	anon := &client{t: t, base: e.base, ip: "203.0.113.7"} // TEST-NET-3 fake public IP

	t.Run("health and ping are public", func(t *testing.T) {
		anon.t = t
		var h struct{ Status, Database string }
		_ = json.Unmarshal(anon.expect(200, "GET", "/health", nil), &h)
		if h.Status != "ok" || h.Database != "connected" {
			t.Fatalf("health: %+v", h)
		}
		anon.expect(200, "GET", "/api/v1/ping", nil)
	})

	t.Run("protected endpoints reject anonymous and bad tokens", func(t *testing.T) {
		anon.t = t
		for _, p := range []string{"/api/v1/projects", "/api/v1/auth/me", "/api/v1/nodes", "/api/v1/settings"} {
			anon.expect(401, "GET", p, nil)
		}
		bad := &client{t: t, base: e.base, token: "tako_tk_forged"}
		bad.expect(401, "GET", "/api/v1/projects", nil)
	})

	t.Run("login validation", func(t *testing.T) {
		anon.t = t
		anon.expect(400, "POST", "/api/v1/auth/login", map[string]string{"email": "", "password": ""})
		anon.expect(401, "POST", "/api/v1/auth/login", map[string]string{"email": e.email, "password": "wrong"})
		anon.expect(401, "POST", "/api/v1/auth/login", map[string]string{"email": "ghost@x.dev", "password": "whatever1"})
	})

	var admin *client
	t.Run("login issues a working session", func(t *testing.T) {
		anon.t = t
		var lr struct {
			Token string
			User  struct{ Email, Role string }
		}
		b := anon.expect(200, "POST", "/api/v1/auth/login", map[string]string{"email": e.email, "password": e.password})
		_ = json.Unmarshal(b, &lr)
		if !strings.HasPrefix(lr.Token, "tako_tk_") || lr.User.Role != "admin" {
			t.Fatalf("login resp: %s", b)
		}
		admin = &client{t: t, base: e.base, token: lr.Token, ip: "198.51.100.23"}
		admin.expect(200, "GET", "/api/v1/auth/me", nil)
	})
	if admin == nil {
		t.FailNow()
	}

	t.Run("project and service lifecycle", func(t *testing.T) {
		admin.t = t
		var p struct{ ID string }
		_ = json.Unmarshal(admin.expect(201, "POST", "/api/v1/projects", map[string]any{
			"name": "E2E Project", "slug": "e2e-project", "environment": "production", "tags": []string{"e2e"},
		}), &p)
		if p.ID == "" {
			t.Fatal("no project id")
		}
		if !bytes.Contains(admin.expect(200, "GET", "/api/v1/projects", nil), []byte(p.ID)) {
			t.Fatal("project missing from list")
		}
		admin.expect(200, "GET", "/api/v1/projects/"+p.ID, nil)
		admin.expect(200, "PUT", "/api/v1/projects/"+p.ID, map[string]any{"description": "updated"})
		admin.expect(404, "GET", "/api/v1/projects/does-not-exist", nil)
		admin.expect(400, "POST", "/api/v1/projects", map[string]any{"name": ""})
		admin.expect(200, "GET", "/api/v1/services", nil)
		admin.expect(200, "GET", "/api/v1/nodes", nil)
		admin.expect(200, "GET", "/api/v1/audit-logs", nil)

		// Create a service under this project and verify PUT /env array vs object contract
		var nodes []struct{ ID string }
		_ = json.Unmarshal(admin.expect(200, "GET", "/api/v1/nodes", nil), &nodes)
		if len(nodes) > 0 {
			var svc struct{ ID string }
			_ = json.Unmarshal(admin.expect(201, "POST", "/api/v1/services", map[string]any{
				"projectId": p.ID,
				"name":      "e2e-svc",
				"slug":      "e2e-svc",
				"type":      "app",
				"nodeId":    nodes[0].ID,
				"image":     "nginx:alpine",
				"ports":     []int{80},
			}), &svc)
			if svc.ID == "" {
				t.Fatal("no service id")
			}
			// Valid bare JSON array body -> 200
			admin.expect(200, "PUT", "/api/v1/services/"+svc.ID+"/env", []map[string]any{
				{"key": "APP_ENV", "value": "e2e", "isSecret": false},
				{"key": "API_KEY", "value": "secret-val", "isSecret": true},
			})
			// Invalid object wrapper -> 400
			admin.expect(400, "PUT", "/api/v1/services/"+svc.ID+"/env", map[string]any{
				"envVars": []map[string]any{{"key": "BAD", "value": "1"}},
			})
			// Cleanup service
			code, _ := admin.do("DELETE", "/api/v1/services/"+svc.ID, nil)
			if code != 200 && code != 204 {
				t.Fatalf("delete service: %d", code)
			}
		}

		code, _ := admin.do("DELETE", "/api/v1/projects/"+p.ID, nil)
		if code != 200 && code != 204 {
			t.Fatalf("delete project: %d", code)
		}
		admin.expect(404, "GET", "/api/v1/projects/"+p.ID, nil)
	})

	t.Run("RBAC and per-user session isolation", func(t *testing.T) {
		admin.t = t
		memberEmail := fmt.Sprintf("e2e-member-%d@gettako.dev", time.Now().UnixNano())
		memberPass := "MemberPass123!"
		var createdUser struct{ ID string }
		_ = json.Unmarshal(admin.expect(201, "POST", "/api/v1/auth/users", map[string]string{
			"name":     "E2E Member",
			"email":    memberEmail,
			"password": memberPass,
			"role":     "member",
		}), &createdUser)
		if createdUser.ID == "" {
			t.Fatal("expected created member user id")
		}
		t.Cleanup(func() {
			admin.t = t
			_, _ = admin.do("DELETE", "/api/v1/auth/users/"+createdUser.ID, nil)
		})

		// Login as member (two sessions for member)
		memberAnon := &client{t: t, base: e.base, ip: "203.0.113.41"}
		var lr1, lr2 struct{ Token string }
		_ = json.Unmarshal(memberAnon.expect(200, "POST", "/api/v1/auth/login", map[string]string{
			"email": memberEmail, "password": memberPass,
		}), &lr1)
		_ = json.Unmarshal(memberAnon.expect(200, "POST", "/api/v1/auth/login", map[string]string{
			"email": memberEmail, "password": memberPass,
		}), &lr2)

		member1 := &client{t: t, base: e.base, token: lr1.Token, ip: "203.0.113.41"}
		member2 := &client{t: t, base: e.base, token: lr2.Token, ip: "203.0.113.41"}

		// Member can access /auth/me but is forbidden on admin-only user management
		member1.expect(200, "GET", "/api/v1/auth/me", nil)
		member1.expect(403, "POST", "/api/v1/auth/users", map[string]string{
			"name": "Nope", "email": "nope@gettako.dev", "password": "Password123!", "role": "member",
		})

		// Both admin and member initialize their own sessions
		var adminSess, memberSess []struct {
			ID     string `json:"id"`
			UserID string `json:"userId"`
		}
		_ = json.Unmarshal(admin.expect(200, "GET", "/api/v1/auth/sessions", nil), &adminSess)
		_ = json.Unmarshal(member1.expect(200, "GET", "/api/v1/auth/sessions", nil), &memberSess)
		if len(adminSess) == 0 || len(memberSess) == 0 {
			t.Fatalf("expected non-empty sessions: admin=%d member=%d", len(adminSess), len(memberSess))
		}
		for _, s := range memberSess {
			if s.UserID != createdUser.ID {
				t.Fatalf("member saw session belonging to %s", s.UserID)
			}
		}

		// Deleting non-existent or cross-user session ID returns 404
		member1.expect(404, "DELETE", "/api/v1/auth/sessions/non-existent-session", nil)
		admin.expect(404, "DELETE", "/api/v1/auth/sessions/non-existent-session", nil)

		// Member revoke-others invalidates member's 2nd token, keeps member's 1st token & admin's token intact
		member1.expect(200, "POST", "/api/v1/auth/sessions/revoke-others", nil)
		member1.expect(200, "GET", "/api/v1/auth/me", nil)
		member2.expect(401, "GET", "/api/v1/auth/me", nil)
		admin.expect(200, "GET", "/api/v1/auth/me", nil)
	})

	t.Run("login brute force is rate limited per IP", func(t *testing.T) {
		victim := &client{t: t, base: e.base, ip: "192.0.2.99"}
		var last int
		for i := 0; i < 12; i++ {
			last, _ = victim.do("POST", "/api/v1/auth/login", map[string]string{"email": e.email, "password": fmt.Sprintf("bad-%d", i)})
		}
		if last != 429 {
			t.Fatalf("expected 429 after repeated failures, got %d", last)
		}
		// the correct password from the blocked IP is still refused
		if code, _ := victim.do("POST", "/api/v1/auth/login", map[string]string{"email": e.email, "password": e.password}); code != 429 {
			t.Fatalf("blocked IP must stay blocked, got %d", code)
		}
		// prepending a spoofed leftmost XFF entry must not bypass the block (rightmost untrusted wins)
		spoofed := &client{t: t, base: e.base, ip: "198.51.100.250, 192.0.2.99"}
		if code, _ := spoofed.do("POST", "/api/v1/auth/login", map[string]string{"email": e.email, "password": e.password}); code != 429 {
			t.Fatalf("leftmost XFF spoof must not bypass rate limit, got %d", code)
		}
		// a different (spoofed) client IP is unaffected
		other := &client{t: t, base: e.base, ip: "192.0.2.100"}
		other.expect(200, "POST", "/api/v1/auth/login", map[string]string{"email": e.email, "password": e.password})

		// 10 failures on a member account from a shared IP must NOT lock out admin on the same IP
		shared := &client{t: t, base: e.base, ip: "192.0.2.101"}
		for i := 0; i < 10; i++ {
			shared.expect(401, "POST", "/api/v1/auth/login", map[string]string{"email": "member@example.com", "password": fmt.Sprintf("bad-%d", i)})
		}
		shared.expect(429, "POST", "/api/v1/auth/login", map[string]string{"email": "member@example.com", "password": "bad-final"})
		shared.expect(200, "POST", "/api/v1/auth/login", map[string]string{"email": e.email, "password": e.password})
	})

	t.Run("TOTP 2FA setup, challenge, login, and verified disable", func(t *testing.T) {
		admin.t = t
		var setup struct {
			Secret     string `json:"secret"`
			OTPAuthURL string `json:"otpauthUrl"`
		}
		_ = json.Unmarshal(admin.expect(200, "POST", "/api/v1/auth/2fa/setup", map[string]string{"password": e.password}), &setup)
		if setup.Secret == "" || setup.OTPAuthURL == "" {
			t.Fatalf("expected non-empty 2FA setup response, got %+v", setup)
		}
		admin.expect(400, "PUT", "/api/v1/auth/2fa", map[string]any{"enabled": true})
		admin.expect(400, "PUT", "/api/v1/auth/2fa", map[string]any{"enabled": true, "code": "000000"})

		code, err := security.GenerateTOTPCode(setup.Secret, time.Now())
		if err != nil {
			t.Fatalf("GenerateTOTPCode failed: %v", err)
		}
		admin.expect(200, "PUT", "/api/v1/auth/2fa", map[string]any{"enabled": true, "code": code})

		totpClient := &client{t: t, base: e.base, ip: "192.0.2.150"}
		var challenge map[string]any
		_ = json.Unmarshal(totpClient.expect(200, "POST", "/api/v1/auth/login", map[string]string{
			"email":    e.email,
			"password": e.password,
		}), &challenge)
		if challenge["requiresTwoFactor"] != true {
			t.Fatalf("expected requiresTwoFactor=true, got %+v", challenge)
		}
		if _, hasToken := challenge["token"]; hasToken {
			t.Fatalf("2FA challenge must not return a token")
		}

		totpClient.expect(401, "POST", "/api/v1/auth/login", map[string]string{
			"email":    e.email,
			"password": e.password,
			"totpCode": "000000",
		})

		code2, _ := security.GenerateTOTPCode(setup.Secret, time.Now().Add(30*time.Second)) // the first one is used up
		var loggedIn struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(totpClient.expect(200, "POST", "/api/v1/auth/login", map[string]string{
			"email":    e.email,
			"password": e.password,
			"totpCode": code2,
		}), &loggedIn)
		if loggedIn.Token == "" {
			t.Fatalf("expected session token after valid TOTP login")
		}

		admin.expect(400, "PUT", "/api/v1/auth/2fa", map[string]any{"enabled": false})
		admin.expect(200, "PUT", "/api/v1/auth/2fa", map[string]any{"enabled": false, "password": e.password})
	})

	t.Run("logout invalidates the session", func(t *testing.T) {
		admin.t = t
		var lr struct{ Token string }
		_ = json.Unmarshal(anon.expect(200, "POST", "/api/v1/auth/login", map[string]string{"email": e.email, "password": e.password}), &lr)
		c := &client{t: t, base: e.base, token: lr.Token}
		c.expect(200, "GET", "/api/v1/auth/me", nil)
		code, _ := c.do("POST", "/api/v1/auth/logout", nil)
		if code != 200 && code != 204 {
			t.Fatalf("logout: %d", code)
		}
		c.expect(401, "GET", "/api/v1/auth/me", nil)
	})

	t.Run("agent gRPC: mTLS enroll, register, heartbeat, revoke", func(t *testing.T) {
		if e.grpcAddr == "" {
			t.Skip("TAKO_E2E_GRPC_ADDR not set")
		}
		var issued struct {
			Token         string `json:"token"`
			CAFingerprint string `json:"ca_fingerprint"`
		}
		if err := json.Unmarshal(admin.expect(200, "POST", "/api/v1/nodes/enroll-token", nil), &issued); err != nil || issued.Token == "" || issued.CAFingerprint == "" {
			t.Fatalf("enroll-token response: %+v %v", issued, err)
		}
		var cert *tls.Certificate
		dial := func() *grpc.ClientConn {
			cfg := &tls.Config{
				MinVersion:         tls.VersionTLS13,
				InsecureSkipVerify: true, // pinned below
				VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
					sum := sha256.Sum256(raw[len(raw)-1])
					if hex.EncodeToString(sum[:]) != issued.CAFingerprint {
						return fmt.Errorf("CA fingerprint mismatch")
					}
					return nil
				},
			}
			if cert != nil {
				cfg.Certificates = []tls.Certificate{*cert}
			}
			conn, err := grpc.NewClient(e.grpcAddr, grpc.WithTransportCredentials(credentials.NewTLS(cfg)))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = conn.Close() })
			return conn
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		anon := takov1.NewAgentServiceClient(dial())
		if _, err := anon.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "e2e-node"}); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("heartbeat without client certificate must be rejected: %v", err)
		}
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		csr, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "e2e-node"}}, key)
		csrPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr}))
		if _, err := anon.Enroll(ctx, &takov1.EnrollRequest{Token: "wrong", CsrPem: csrPEM, Name: "rogue"}); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("wrong enroll token must be rejected: %v", err)
		}
		resp, err := anon.Enroll(ctx, &takov1.EnrollRequest{Token: issued.Token, CsrPem: csrPEM, Name: "e2e-node", IpAddress: "10.0.0.50", PublicIp: "203.0.113.50"})
		if err != nil {
			t.Fatalf("enroll: %v", err)
		}
		block, _ := pem.Decode([]byte(resp.GetCertPem()))
		cert = &tls.Certificate{Certificate: [][]byte{block.Bytes}, PrivateKey: key}
		if _, err := anon.Enroll(ctx, &takov1.EnrollRequest{Token: issued.Token, CsrPem: csrPEM, Name: "again"}); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("enrollment token must be single-use: %v", err)
		}

		id := resp.GetNodeId()
		ac := takov1.NewAgentServiceClient(dial())
		if _, err := ac.RegisterNode(ctx, &takov1.RegisterNodeRequest{Name: "e2e-node", IpAddress: "10.0.0.50"}); err != nil {
			t.Fatalf("register: %v", err)
		}
		if _, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id, CpuPercent: 5}); err != nil {
			t.Fatalf("mTLS heartbeat: %v", err)
		}
		if _, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "someone-else"}); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("certificate must be scoped to its node: %v", err)
		}
		if !bytes.Contains(admin.expect(200, "GET", "/api/v1/nodes", nil), []byte(id)) {
			t.Fatal("registered node not visible via REST")
		}
		admin.expect(200, "DELETE", "/api/v1/nodes/"+id, nil)
		if _, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id}); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("deleted node's certificate must be rejected before expiry: %v", err)
		}
	})
}

func TestE2E_UntrustedProxyIgnoresXFF(t *testing.T) {
	if os.Getenv("TAKO_E2E_BASE_URL") != "" {
		t.Skip("requires dedicated local server with custom TAKO_TRUSTED_PROXIES")
	}
	// Only trust an unreachable CIDR so loopback (127.0.0.1) is untrusted.
	e := setupWithEnv(t, "TAKO_TRUSTED_PROXIES=10.255.255.0/24")

	var last int
	for i := 0; i < 12; i++ {
		c := &client{t: t, base: e.base, ip: fmt.Sprintf("203.0.113.%d", i+1)}
		last, _ = c.do("POST", "/api/v1/auth/login", map[string]string{
			"email":    e.email,
			"password": fmt.Sprintf("wrong-%d", i),
		})
	}
	if last != 429 {
		t.Fatalf("expected 429 when untrusted peer rotates X-Forwarded-For, got %d", last)
	}
}
