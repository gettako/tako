package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
)

// as sends a request with the session of a new user of the given role.
func (r *alertRig) as(role string) func(method, path, body string) (int, string) {
	r.t.Helper()
	user, err := r.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: "u-" + role, Name: role, Email: role + "@example.com", PasswordHash: "x", Role: role})
	if err != nil {
		r.t.Fatal(err)
	}
	r.orch.RegisterUserSession("token-"+role, user)
	return func(method, path, body string) (int, string) {
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer token-"+role)
		w := httptest.NewRecorder()
		r.router.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
}

// #440
func TestAUserIsNotCreatedWithoutAPassword(t *testing.T) {
	rig := newAlertRig(t)
	if rec := rig.request(http.MethodPost, "/auth/users", `{"name":"N","email":"n@example.com"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("create = %d %s", rec.Code, rec.Body)
	}
}

// #444: an invite for the email of a member was a way to reset their password and skip their 2FA.
func TestAnInviteLeavesAnExistingAccountAlone(t *testing.T) {
	rig := newAlertRig(t)
	rig.as("member")
	rig.set("user_invites", []map[string]string{{"token": "tok", "email": "Member@example.com"}})
	rec := rig.request(http.MethodPost, "/auth/invite/accept", `{"token":"tok","email":"Member@example.com","name":"X","password":"long enough"}`)
	if rec.Code != http.StatusConflict || len(rec.Result().Cookies()) != 0 {
		t.Errorf("accept = %d %s", rec.Code, rec.Body)
	}
	user, err := rig.orch.Queries().GetUserByEmail(context.Background(), "member@example.com")
	if err != nil || user.PasswordHash != "x" || user.Name != "member" {
		t.Errorf("the account changed: %+v (%v)", user, err)
	}
}

// #444
func TestAnInviteWorksOnce(t *testing.T) {
	rig := newAlertRig(t)
	rig.set("user_invites", []map[string]string{{"token": "tok"}, {"token": "other", "email": "o@example.com"}})
	codes := make([]int, 8)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			body := `{"token":"tok","email":"i` + string(rune('a'+i)) + `@example.com","name":"I","password":"long enough"}`
			codes[i] = rig.request(http.MethodPost, "/auth/invite/accept", body).Code
		})
	}
	wg.Wait()
	accepted := 0
	for _, code := range codes {
		if code == http.StatusOK {
			accepted++
		}
	}
	var left string
	_ = rig.orch.DB().QueryRow(`SELECT value FROM cluster_settings WHERE key = 'user_invites'`).Scan(&left)
	if accepted != 1 || strings.Contains(left, `"tok"`) || !strings.Contains(left, "other") {
		t.Errorf("answers %v, invites left %s", codes, left)
	}
}

// #443: a member removed a domain with a password on it and added it again without one.
func TestAMemberCannotTakeThePasswordOffADomain(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'not_deployed')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, basic_auth) VALUES ('locked', 's', 'locked.example.com', '["a:b"]'), ('open', 's', 'open.example.com', '')`)
	member := rig.as("member")
	for _, try := range [][3]string{
		{http.MethodDelete, "/services/s/domains/locked", ""},
		{http.MethodPatch, "/services/s", `{"domains":[{"domain":"open.example.com"}]}`},
		{http.MethodDelete, "/services/s", ""},
		{http.MethodDelete, "/projects/p?cascade=true", ""},
	} {
		if code, body := member(try[0], try[1], try[2]); code != http.StatusForbidden || !strings.Contains(body, "locked.example.com") {
			t.Errorf("%s %s = %d %s", try[0], try[1], code, body)
		}
	}
	var auth string
	if err := rig.orch.DB().QueryRow(`SELECT basic_auth FROM service_domains WHERE id = 'locked'`).Scan(&auth); err != nil || auth != `["a:b"]` {
		t.Errorf("the domain lost its password: %q (%v)", auth, err)
	}

	if code, body := member(http.MethodPatch, "/services/s", `{"domains":[{"domain":"locked.example.com"},{"domain":"open.example.com"}]}`); code != http.StatusOK {
		t.Errorf("a member keeps both = %d %s", code, body)
	}
	if err := rig.orch.DB().QueryRow(`SELECT basic_auth FROM service_domains WHERE domain = 'locked.example.com'`).Scan(&auth); err != nil || auth != `["a:b"]` {
		t.Errorf("saving took the password off: %q (%v)", auth, err)
	}
	var open, locked string
	_ = rig.orch.DB().QueryRow(`SELECT id FROM service_domains WHERE domain = 'open.example.com'`).Scan(&open)
	_ = rig.orch.DB().QueryRow(`SELECT id FROM service_domains WHERE domain = 'locked.example.com'`).Scan(&locked)
	if code, body := member(http.MethodDelete, "/services/s/domains/"+open, ""); code != http.StatusOK {
		t.Errorf("a member removes an open domain = %d %s", code, body)
	}
	if rec := rig.request(http.MethodDelete, "/services/s/domains/"+locked, ""); rec.Code != http.StatusOK {
		t.Errorf("an admin removes a protected domain = %d %s", rec.Code, rec.Body)
	}
}

// #464: a password that was once a default is in the source, so anyone who knows the email had the
// account.
func TestAPublicPasswordNoLongerSignsIn(t *testing.T) {
	rig := newAlertRig(t)
	for _, password := range []string{"admin123456", "password123"} {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		email := password + "@example.com"
		if _, err := rig.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: password, Name: "Old", Email: email, PasswordHash: string(hash), Role: "admin"}); err != nil {
			t.Fatal(err)
		}
		signIn := `{"email":"` + email + `","password":"` + password + `"}`
		rec := rig.request(http.MethodPost, "/auth/login", signIn)
		if rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) != 0 || !strings.Contains(rec.Body.String(), "tako user reset-password "+email) {
			t.Errorf("sign-in with %s = %d %s", password, rec.Code, rec.Body)
		}
		if rec := rig.request(http.MethodPost, "/auth/users", `{"name":"N","email":"n@example.com","password":"`+password+`"}`); rec.Code != http.StatusBadRequest {
			t.Errorf("a new user with %s = %d %s, want 400", password, rec.Code, rec.Body)
		}
		if _, err := store.ResetUserPassword(context.Background(), rig.orch.DB(), email, password); err == nil {
			t.Errorf("the reset took %s", password)
		}
		if _, err := store.ResetUserPassword(context.Background(), rig.orch.DB(), email, "a new one of its own"); err != nil {
			t.Fatal(err)
		}
		if rec := rig.request(http.MethodPost, "/auth/login", `{"email":"`+email+`","password":"a new one of its own"}`); rec.Code != http.StatusOK {
			t.Errorf("sign-in after the reset = %d %s", rec.Code, rec.Body)
		}
	}
}

// #465: a stolen session could move the account to another email.
func TestTheEmailOnlyChangesWithThePassword(t *testing.T) {
	e := newPasskeyEnv(t)
	owner, stolen := e.user("owner", "owner@example.com", "member")
	e.orch.RegisterUserSession("token-other", owner)
	put := func(body map[string]any) *httptest.ResponseRecorder {
		return e.do(http.MethodPut, "/api/v1/auth/profile", stolen, body, "")
	}
	email := func() string {
		t.Helper()
		u, err := e.orch.Queries().GetUserByID(context.Background(), owner.ID)
		if err != nil {
			t.Fatal(err)
		}
		return u.Email
	}
	for want, body := range map[int]map[string]any{
		http.StatusBadRequest: {"name": "O", "email": "thief@example.com"},
		http.StatusForbidden:  {"name": "O", "email": "thief@example.com", "password": "wrong"},
	} {
		if rec := put(body); rec.Code != want || email() != "owner@example.com" {
			t.Errorf("%v = %d %s, email %s", body, rec.Code, rec.Body, email())
		}
	}
	for _, bad := range []string{"no-address", "O <o@example.com>", "a b@example.com"} {
		if rec := put(map[string]any{"name": "O", "email": bad, "password": "secret12345"}); rec.Code != http.StatusBadRequest {
			t.Errorf("email %q = %d %s, want 400", bad, rec.Code, rec.Body)
		}
	}
	if rec := put(map[string]any{"name": "Renamed", "email": "owner@example.com"}); rec.Code != http.StatusOK {
		t.Errorf("a new name alone = %d %s", rec.Code, rec.Body)
	}
	if _, ok := e.orch.GetUserSession("token-other"); !ok {
		t.Error("a new name signed out the other session")
	}
	if rec := put(map[string]any{"name": "O", "email": "new@example.com", "password": "secret12345"}); rec.Code != http.StatusOK || email() != "new@example.com" {
		t.Errorf("with the password = %d %s", rec.Code, rec.Body)
	}
	if _, ok := e.orch.GetUserSession("token-other"); ok {
		t.Error("the other session outlived the change")
	}
	if _, ok := e.orch.GetUserSession(stolen); !ok {
		t.Error("the session that made the change was signed out")
	}
}

// #665
func TestOnlyAnAdminSendsAnInvite(t *testing.T) {
	rig := newAlertRig(t)
	rig.set("user_invites", []map[string]string{{"id": "inv-1", "email": "sam@example.com", "token": "tok-secret"}})
	const path, body = "/auth/invites/inv-1/email", `{"consoleUrl":"https://tako.example.com"}`
	if code, _ := rig.as("member")(http.MethodPost, path, body); code != http.StatusForbidden {
		t.Errorf("as a member = %d", code)
	}
	admin := rig.as("admin")
	code, answer := admin(http.MethodPost, path, body)
	if code != http.StatusBadGateway || !strings.Contains(answer, "no mail server is set") || strings.Contains(answer, "tok-secret") {
		t.Errorf("without a mail server = %d %s", code, answer)
	}
	if code, answer := admin(http.MethodPost, "/auth/invites/gone/email", body); code != http.StatusBadRequest {
		t.Errorf("an unknown invite = %d %s", code, answer)
	}
	// The invite is still there, so its link works.
	if code, answer := admin(http.MethodGet, "/settings/user_invites", ""); code != http.StatusOK || !strings.Contains(answer, "tok-secret") {
		t.Errorf("the invites = %d %s", code, answer)
	}
}
