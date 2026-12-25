package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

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
