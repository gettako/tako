package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/store/db"
)

// #308: handle and timezone belong to the user who set them, and any role can set them.
func TestProfileFieldsArePerUser(t *testing.T) {
	rig := newAlertRig(t)
	for id, role := range map[string]string{"ann": "admin", "bob": "member"} {
		user, err := rig.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: id, Name: id, Email: id + "@example.com", PasswordHash: passkeyTestHash, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		rig.orch.RegisterUserSession("token-"+id, user)
	}
	call := func(who, method, path, body string) (int, AuthUserResponse) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer token-"+who)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)
		var out struct {
			AuthUserResponse
			User *AuthUserResponse
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s = %s", method, path, rec.Body)
		}
		if out.User != nil {
			return rec.Code, *out.User
		}
		return rec.Code, out.AuthUserResponse
	}
	expect := func(who, name, handle, timezone string) {
		t.Helper()
		if _, u := call(who, http.MethodGet, "/auth/me", ""); u.Name != name || u.Handle != handle || u.Timezone != timezone {
			t.Errorf("%s = %+v, want %q %q %q", who, u, name, handle, timezone)
		}
	}

	// The shared setting of earlier versions is nobody's.
	rig.exec(`INSERT INTO cluster_settings (key, value) VALUES ('user_profile_extra', '{"handle":"old","timezone":"UTC"}')`)
	expect("ann", "ann", "", "")

	if code, u := call("bob", http.MethodPut, "/auth/profile", `{"name":"Bob","email":"bob@example.com","handle":" bobby ","timezone":"Asia/Tokyo"}`); code != http.StatusOK || u.Handle != "bobby" || u.Timezone != "Asia/Tokyo" {
		t.Fatalf("a member's save = %d %+v", code, u)
	}
	expect("bob", "Bob", "bobby", "Asia/Tokyo")
	expect("ann", "ann", "", "")
	if code, _ := call("bob", http.MethodPut, "/auth/profile", `{"name":"Robert","email":"bob@example.com"}`); code != http.StatusOK {
		t.Fatalf("save = %d", code)
	}
	expect("bob", "Robert", "bobby", "Asia/Tokyo")

	// Refused as a whole: the address is taken.
	if code, _ := call("bob", http.MethodPut, "/auth/profile", `{"name":"X","email":"ann@example.com","handle":"x","password":"secret12345"}`); code < 400 {
		t.Fatalf("a taken address = %d", code)
	}
	expect("bob", "Robert", "bobby", "Asia/Tokyo")
}
