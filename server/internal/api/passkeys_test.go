package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"golang.org/x/crypto/bcrypt"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

const passkeyTestOrigin = "https://tako.example.com"

var b64 = base64.RawURLEncoding

// softKey is a software authenticator shaped like Bitwarden's: ES256, "none" attestation,
// discoverable, user verified, backup eligible and backed up, no authenticator attachment.
type softKey struct {
	key    *ecdsa.PrivateKey
	credID []byte
	userID string
	count  uint32
}

func newSoftKey(t *testing.T) *softKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	_, _ = rand.Read(id)
	return &softKey{key: k, credID: id}
}

func clientData(typ, challenge string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": passkeyTestOrigin, "crossOrigin": false})
	return b
}

func rpHash() [32]byte { return sha256.Sum256([]byte("tako.example.com")) }

// attest answers a registration challenge.
func (s *softKey) attest(t *testing.T, challenge string) json.RawMessage {
	t.Helper()
	cose, err := cbor.Marshal(map[int]any{
		1: 2, 3: -7, -1: 1,
		-2: s.key.PublicKey.X.FillBytes(make([]byte, 32)),
		-3: s.key.PublicKey.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		t.Fatal(err)
	}
	h := rpHash()
	auth := append([]byte{}, h[:]...)
	auth = append(auth, 0x01|0x04|0x08|0x10|0x40) // UP, UV, BE, BS, AT
	auth = append(auth, 0, 0, 0, 0)
	auth = append(auth, make([]byte, 16)...) // aaguid
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(s.credID)))
	auth = append(auth, s.credID...)
	auth = append(auth, cose...)
	att, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(s.credID), "rawId": b64.EncodeToString(s.credID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(clientData("webauthn.create", challenge)),
			"attestationObject": b64.EncodeToString(att),
		},
	})
	return out
}

// assert answers a login challenge.
func (s *softKey) assert(t *testing.T, challenge string) json.RawMessage {
	t.Helper()
	s.count++
	h := rpHash()
	auth := append([]byte{}, h[:]...)
	auth = append(auth, 0x01|0x04|0x08|0x10)
	auth = binary.BigEndian.AppendUint32(auth, s.count)
	cd := clientData("webauthn.get", challenge)
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, auth...), cdHash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, s.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(s.credID), "rawId": b64.EncodeToString(s.credID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(cd),
			"authenticatorData": b64.EncodeToString(auth),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString([]byte(s.userID)),
		},
	})
	return out
}

// passkeyTestHash is that of "secret12345", which every user of these tests has.
var passkeyTestHash = func() string {
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret12345"), bcrypt.MinCost)
	return string(hash)
}()

type passkeyEnv struct {
	t      *testing.T
	orch   *orchestrator.Orchestrator
	router http.Handler
}

func newPasskeyEnv(t *testing.T) *passkeyEnv {
	t.Helper()
	sqlDB, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if err := storetest.Migrate(sqlDB); err != nil {
		t.Fatal(err)
	}
	if err := store.SeedDefaultAdmin(context.Background(), sqlDB, "admin@gettako.dev", "secret12345"); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(sqlDB, events.NewBus(), "test-secret")
	return &passkeyEnv{t: t, orch: orch, router: CheckAnswers(t, NewRouter(sqlDB, orch))}
}

func (e *passkeyEnv) user(id, email, role string) (db.User, string) {
	e.t.Helper()
	u, err := e.orch.Queries().GetUserByID(context.Background(), id)
	if err != nil {
		u, err = e.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: id, Name: email, Email: email, PasswordHash: passkeyTestHash, Role: role})
		if err != nil {
			e.t.Fatal(err)
		}
	}
	token := "token-" + id
	e.orch.RegisterUserSession(token, u)
	return u, token
}

func (e *passkeyEnv) do(method, path, token string, body any, origin string) *httptest.ResponseRecorder {
	e.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if u, err := url.Parse(origin); err == nil && origin != "" {
		req.Header.Set("Origin", origin)
		req.Host = u.Host
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	return w
}

type optionsResp struct {
	SessionID string `json:"sessionId"`
	Options   struct {
		PublicKey struct {
			Challenge              string         `json:"challenge"`
			AuthenticatorSelection map[string]any `json:"authenticatorSelection"`
			ExcludeCredentials     []any          `json:"excludeCredentials"`
		} `json:"publicKey"`
	} `json:"options"`
}

func (e *passkeyEnv) options(path, token string) optionsResp {
	e.t.Helper()
	w := e.do(http.MethodPost, path, token, map[string]any{"password": "secret12345"}, passkeyTestOrigin)
	if w.Code != http.StatusOK {
		e.t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
	var o optionsResp
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		e.t.Fatal(err)
	}
	return o
}

func (e *passkeyEnv) register(token string, k *softKey, name string) *httptest.ResponseRecorder {
	o := e.options("/api/v1/auth/passkeys/options", token)
	return e.do(http.MethodPost, "/api/v1/auth/passkeys", token,
		map[string]any{"sessionId": o.SessionID, "name": name, "credential": k.attest(e.t, o.Options.PublicKey.Challenge)}, passkeyTestOrigin)
}

func (e *passkeyEnv) login(credential func(challenge string) json.RawMessage) *httptest.ResponseRecorder {
	o := e.options("/api/v1/auth/passkey/login/options", "")
	return e.do(http.MethodPost, "/api/v1/auth/passkey/login", "",
		map[string]any{"sessionId": o.SessionID, "credential": credential(o.Options.PublicKey.Challenge)}, passkeyTestOrigin)
}

func loginUserID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var resp LoginResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.User.ID
}

// The main case: a Bitwarden-style authenticator registers and signs in, and the session is its
// owner's, not the first user's.
func TestPasskeyRegisterAndLoginWithBitwarden(t *testing.T) {
	e := newPasskeyEnv(t)
	e.user("usr-bob", "bob@gettako.dev", "member")
	_, bobToken := e.user("usr-bob", "bob@gettako.dev", "member")

	reg := e.options("/api/v1/auth/passkeys/options", bobToken)
	sel := reg.Options.PublicKey.AuthenticatorSelection
	if _, set := sel["authenticatorAttachment"]; set {
		t.Fatalf("authenticatorAttachment must not be requested or password managers are not offered: %v", sel)
	}
	if sel["residentKey"] != "required" {
		t.Fatalf("passkeys must be discoverable: %v", sel)
	}

	bw := newSoftKey(t)
	bw.userID = "usr-bob"
	if w := e.register(bobToken, bw, "Bitwarden"); w.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", w.Code, w.Body.String())
	}

	w := e.login(func(c string) json.RawMessage { return bw.assert(t, c) })
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	if got := loginUserID(t, w); got != "usr-bob" {
		t.Fatalf("session must belong to the credential owner, got %q", got)
	}
	if !strings.Contains(w.Header().Get("Set-Cookie"), sessionCookieName) {
		t.Fatal("expected a session cookie")
	}

	// A second registration offers to exclude the key that is already stored.
	again := e.options("/api/v1/auth/passkeys/options", bobToken)
	if len(again.Options.PublicKey.ExcludeCredentials) != 1 {
		t.Fatalf("expected the existing credential to be excluded, got %v", again.Options.PublicKey.ExcludeCredentials)
	}
}

// #310: the login itself is made by the owner of the passkey.
func TestPasskeyLoginIsAuditedAsItsOwner(t *testing.T) {
	e := newPasskeyEnv(t)
	bob, token := e.user("usr-bob", "bob@example.com", "member")
	key := newSoftKey(t)
	key.userID = bob.ID
	if w := e.register(token, key, "Laptop"); w.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", w.Code, w.Body)
	}
	if w := e.login(func(c string) json.RawMessage { return key.assert(t, c) }); w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	logs, err := e.orch.Queries().ListAuditLogs(context.Background(), db.ListAuditLogsParams{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Action != "login_passkey" || logs[0].ActorID != bob.ID || logs[0].ActorName != bob.Name || logs[0].ActorEmail != bob.Email {
		t.Fatalf("audit = %+v", logs)
	}
}

func TestPasskeyLoginRejectsWhatIsNotAValidAssertion(t *testing.T) {
	e := newPasskeyEnv(t)
	_, token := e.user("usr-bob", "bob@gettako.dev", "member")
	bw := newSoftKey(t)
	bw.userID = "usr-bob"
	if w := e.register(token, bw, "Bitwarden"); w.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", w.Code, w.Body.String())
	}

	t.Run("a bare credential id", func(t *testing.T) {
		w := e.do(http.MethodPost, "/api/v1/auth/passkey/login", "",
			map[string]any{"credentialId": b64.EncodeToString(bw.credID)}, passkeyTestOrigin)
		if w.Code == http.StatusOK || strings.Contains(w.Body.String(), `"token"`) {
			t.Fatalf("a credential id alone must not sign in: %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("a credential id with a challenge but no signature", func(t *testing.T) {
		w := e.login(func(c string) json.RawMessage {
			out, _ := json.Marshal(map[string]any{
				"id": b64.EncodeToString(bw.credID), "rawId": b64.EncodeToString(bw.credID), "type": "public-key",
				"response": map[string]any{"clientDataJSON": b64.EncodeToString(clientData("webauthn.get", c))},
			})
			return out
		})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
	})

	t.Run("an assertion from a credential that was never registered", func(t *testing.T) {
		stranger := newSoftKey(t)
		stranger.userID = "usr-bob"
		w := e.login(func(c string) json.RawMessage { return stranger.assert(t, c) })
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("a registered credential id signed with another key", func(t *testing.T) {
		forger := newSoftKey(t)
		forger.credID = bw.credID
		forger.userID = "usr-bob"
		w := e.login(func(c string) json.RawMessage { return forger.assert(t, c) })
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("a user handle that names someone else", func(t *testing.T) {
		liar := *bw
		liar.userID = "usr-admin"
		w := e.login(func(c string) json.RawMessage { return liar.assert(t, c) })
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("a challenge can be used once", func(t *testing.T) {
		o := e.options("/api/v1/auth/passkey/login/options", "")
		cred := bw.assert(t, o.Options.PublicKey.Challenge)
		body := map[string]any{"sessionId": o.SessionID, "credential": cred}
		if w := e.do(http.MethodPost, "/api/v1/auth/passkey/login", "", body, passkeyTestOrigin); w.Code != http.StatusOK {
			t.Fatalf("first use: %d %s", w.Code, w.Body.String())
		}
		if w := e.do(http.MethodPost, "/api/v1/auth/passkey/login", "", body, passkeyTestOrigin); w.Code != http.StatusUnauthorized {
			t.Fatalf("replay must be refused, got %d", w.Code)
		}
	})

	t.Run("an answer to a different challenge", func(t *testing.T) {
		a := e.options("/api/v1/auth/passkey/login/options", "")
		b := e.options("/api/v1/auth/passkey/login/options", "")
		w := e.do(http.MethodPost, "/api/v1/auth/passkey/login", "",
			map[string]any{"sessionId": a.SessionID, "credential": bw.assert(t, b.Options.PublicKey.Challenge)}, passkeyTestOrigin)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
	})

	t.Run("an unknown challenge", func(t *testing.T) {
		w := e.do(http.MethodPost, "/api/v1/auth/passkey/login", "",
			map[string]any{"sessionId": "nope", "credential": bw.assert(t, "x")}, passkeyTestOrigin)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
	})
}

func TestPasskeyChallengeExpires(t *testing.T) {
	e := newPasskeyEnv(t)
	_, token := e.user("usr-bob", "bob@gettako.dev", "member")
	o := e.options("/api/v1/auth/passkeys/options", token)
	globalPasskeyChallenges.expire(o.SessionID)

	bw := newSoftKey(t)
	w := e.do(http.MethodPost, "/api/v1/auth/passkeys", token,
		map[string]any{"sessionId": o.SessionID, "name": "late", "credential": bw.attest(t, o.Options.PublicKey.Challenge)}, passkeyTestOrigin)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("an expired challenge must be refused, got %d", w.Code)
	}
}

func TestPasskeyRegistrationIsBoundToTheUserWhoStartedIt(t *testing.T) {
	e := newPasskeyEnv(t)
	_, bobToken := e.user("usr-bob", "bob@gettako.dev", "member")
	_, carolToken := e.user("usr-carol", "carol@gettako.dev", "member")
	o := e.options("/api/v1/auth/passkeys/options", bobToken)
	k := newSoftKey(t)
	w := e.do(http.MethodPost, "/api/v1/auth/passkeys", carolToken,
		map[string]any{"sessionId": o.SessionID, "name": "stolen", "credential": k.attest(t, o.Options.PublicKey.Challenge)}, passkeyTestOrigin)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("another user must not finish bob's registration, got %d", w.Code)
	}
}

func TestPasskeyListNeverShowsOtherUsersOrCredentialIDs(t *testing.T) {
	e := newPasskeyEnv(t)
	admin, adminToken := e.user(mustAdminID(t, e), "admin@gettako.dev", "admin")
	_, bobToken := e.user("usr-bob", "bob@gettako.dev", "member")

	adminKey := newSoftKey(t)
	adminKey.userID = admin.ID
	if w := e.register(adminToken, adminKey, "Admin Bitwarden"); w.Code != http.StatusCreated {
		t.Fatalf("admin register: %d %s", w.Code, w.Body.String())
	}
	bobKey := newSoftKey(t)
	bobKey.userID = "usr-bob"
	if w := e.register(bobToken, bobKey, "Bob key"); w.Code != http.StatusCreated {
		t.Fatalf("bob register: %d %s", w.Code, w.Body.String())
	}

	w := e.do(http.MethodGet, "/api/v1/auth/passkeys", bobToken, nil, "")
	body := w.Body.String()
	var items []PasskeyItem
	_ = json.Unmarshal(w.Body.Bytes(), &items)
	if len(items) != 1 || items[0].Name != "Bob key" {
		t.Fatalf("bob must see only his own passkey, got %s", body)
	}
	for _, secret := range []string{b64.EncodeToString(adminKey.credID), b64.EncodeToString(bobKey.credID), "Admin Bitwarden", "credentialId"} {
		if strings.Contains(body, secret) {
			t.Fatalf("list leaked %q: %s", secret, body)
		}
	}

	// Bob cannot remove the admin's passkey, and it still signs the admin in.
	var adminItems []PasskeyItem
	_ = json.Unmarshal(e.do(http.MethodGet, "/api/v1/auth/passkeys", adminToken, nil, "").Body.Bytes(), &adminItems)
	if len(adminItems) != 1 {
		t.Fatalf("expected one admin passkey, got %v", adminItems)
	}
	if w := e.do(http.MethodDelete, "/api/v1/auth/passkeys/"+adminItems[0].ID, bobToken, nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("deleting another user's passkey must 404, got %d", w.Code)
	}
	if w := e.login(func(c string) json.RawMessage { return adminKey.assert(t, c) }); w.Code != http.StatusOK || loginUserID(t, w) != admin.ID {
		t.Fatalf("admin passkey should still work: %d %s", w.Code, w.Body.String())
	}

	// Removing your own passkey stops it signing in.
	if w := e.do(http.MethodDelete, "/api/v1/auth/passkeys/"+items[0].ID, bobToken, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("delete own: %d", w.Code)
	}
	if w := e.login(func(c string) json.RawMessage { return bobKey.assert(t, c) }); w.Code != http.StatusUnauthorized {
		t.Fatalf("a removed passkey must not sign in, got %d", w.Code)
	}
}

func TestPasskeyNeedsAnOriginAndSignIn(t *testing.T) {
	e := newPasskeyEnv(t)
	_, token := e.user("usr-bob", "bob@gettako.dev", "member")
	if w := e.do(http.MethodPost, "/api/v1/auth/passkeys/options", token, map[string]any{}, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("missing Origin: %d", w.Code)
	}
	if w := e.do(http.MethodPost, "/api/v1/auth/passkeys/options", token, map[string]any{}, "http://tako.example.com"); w.Code != http.StatusBadRequest {
		t.Fatalf("plain http outside localhost: %d", w.Code)
	}
	if w := e.do(http.MethodPost, "/api/v1/auth/passkeys/options", "", map[string]any{}, passkeyTestOrigin); w.Code != http.StatusUnauthorized {
		t.Fatalf("registration needs a session: %d", w.Code)
	}
}

func mustAdminID(t *testing.T, e *passkeyEnv) string {
	t.Helper()
	u, err := e.orch.Queries().GetUserByEmail(context.Background(), "admin@gettako.dev")
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// #441: a stolen session could add a passkey, which no password change takes away again, or put
// another authenticator in place of the one of the owner.
func TestAWayToSignInIsOnlyAddedWithThePassword(t *testing.T) {
	e := newPasskeyEnv(t)
	_, token := e.user("usr-bob", "bob@gettako.dev", "member")
	t.Cleanup(func() { globalLoginTracker.reset("confirm:usr-bob") })
	const passkey, setup = "/api/v1/auth/passkeys/options", "/api/v1/auth/2fa/setup"
	want := func(status int, path string, body map[string]any) string {
		t.Helper()
		w := e.do(http.MethodPost, path, token, body, passkeyTestOrigin)
		if w.Code != status {
			t.Fatalf("%s %v = %d %s, want %d", path, body, w.Code, w.Body, status)
		}
		return w.Body.String()
	}
	for _, path := range []string{passkey, setup} {
		want(http.StatusBadRequest, path, map[string]any{})
		want(http.StatusForbidden, path, map[string]any{"password": "guess"})
		want(http.StatusOK, path, map[string]any{"password": "secret12345"})
	}

	var answer struct{ Secret string }
	_ = json.Unmarshal([]byte(want(http.StatusOK, setup, map[string]any{"password": "secret12345"})), &answer)
	code := func(step int) string {
		c, err := security.GenerateTOTPCode(answer.Secret, time.Now().Add(time.Duration(step)*30*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if w := e.do(http.MethodPut, "/api/v1/auth/2fa", token, map[string]any{"enabled": true, "code": code(0)}, ""); w.Code != http.StatusOK {
		t.Fatalf("enable = %d %s", w.Code, w.Body)
	}
	for _, path := range []string{passkey, setup} {
		want(http.StatusBadRequest, path, map[string]any{"password": "secret12345"})
		want(http.StatusForbidden, path, map[string]any{"password": "secret12345", "code": "000000"})
	}
	want(http.StatusOK, passkey, map[string]any{"password": "secret12345", "code": code(1)})

	for range 10 {
		want(http.StatusForbidden, passkey, map[string]any{"password": "guess"})
	}
	want(http.StatusTooManyRequests, passkey, map[string]any{"password": "secret12345"})
}
