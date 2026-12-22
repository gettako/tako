package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

// #369
func TestUnknownRolesAndUsersAreRefused(t *testing.T) {
	rig := newAlertRig(t)
	want := func(code int, method, path, body string) []byte {
		t.Helper()
		rec := rig.request(method, path, body)
		if rec.Code != code {
			t.Errorf("%s %s %s = %d %s, want %d", method, path, body, rec.Code, rec.Body, code)
		}
		return rec.Body.Bytes()
	}
	const users = "/auth/users"
	want(http.StatusBadRequest, "POST", users, `{"name":"A","email":"a@example.com","password":"long enough","role":"amdin"}`)
	var user struct{ ID string }
	if err := json.Unmarshal(want(http.StatusCreated, "POST", users, `{"name":"M","email":"m@example.com","password":"long enough"}`), &user); err != nil {
		t.Fatal(err)
	}
	want(http.StatusBadRequest, "PUT", users+"/"+user.ID+"/role", `{"role":"amdin"}`)
	want(http.StatusOK, "PUT", users+"/"+user.ID+"/role", `{"role":"admin"}`)
	want(http.StatusNotFound, "PUT", users+"/none/role", `{"role":"member"}`)
	want(http.StatusNotFound, "DELETE", users+"/none", "")
	want(http.StatusOK, "DELETE", users+"/"+user.ID, "")
}

// #369: an invite made through the settings can carry any text as a role.
func TestAnInviteMakesAMemberWhateverItsRoleSays(t *testing.T) {
	rig := newAlertRig(t)
	rig.set("user_invites", []map[string]string{{"token": "tok", "email": "i@example.com", "role": "amdin"}})
	rec := rig.request(http.MethodPost, "/auth/invite/accept", `{"token":"tok","email":"i@example.com","name":"I","password":"long enough"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	var role string
	if err := rig.orch.DB().QueryRow(`SELECT role FROM users WHERE email = 'i@example.com'`).Scan(&role); err != nil || role != "member" {
		t.Errorf("role = %q (%v), want member", role, err)
	}
}
