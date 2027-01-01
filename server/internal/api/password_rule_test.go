package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"gettako.dev/tako/internal/store/db"
)

// #688: an invite, a new user and a changed password took different lengths. Every new password of an
// account needs 10 characters of any kind.
func TestEveryNewPasswordNeedsTenCharacters(t *testing.T) {
	rig := newAlertRig(t)
	rig.set("user_invites", []map[string]string{{"token": "tok", "email": "i@example.com"}})
	hash, err := bcrypt.GenerateFromPassword([]byte("old"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: "old", Name: "Old", Email: "old@example.com", PasswordHash: string(hash), Role: "member"}); err != nil {
		t.Fatal(err)
	}
	var me string
	if err := rig.orch.DB().QueryRow(`SELECT user_id FROM user_sessions`).Scan(&me); err != nil {
		t.Fatal(err)
	}
	rig.exec(`UPDATE users SET password_hash = ? WHERE id = ?`, string(hash), me)

	for _, tc := range []struct {
		name, method, path, body string
		ok                       int
	}{
		{"new user", http.MethodPost, "/auth/users", `{"name":"N","email":"n@example.com","password":"PW"}`, http.StatusCreated},
		{"invite", http.MethodPost, "/auth/invite/accept", `{"token":"tok","email":"i@example.com","name":"I","password":"PW"}`, http.StatusOK},
		{"changed password", http.MethodPut, "/auth/password", `{"currentPassword":"old","newPassword":"PW"}`, http.StatusOK},
	} {
		// Five letters of two bytes each are still five characters.
		for _, short := range []string{"ninechars", "ééééé"} {
			rec := rig.request(tc.method, tc.path, strings.Replace(tc.body, "PW", short, 1))
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "at least 10 characters") {
				t.Errorf("%s with %q = %d %s", tc.name, short, rec.Code, rec.Body)
			}
		}
		if rec := rig.request(tc.method, tc.path, strings.Replace(tc.body, "PW", "tenletters", 1)); rec.Code != tc.ok {
			t.Errorf("%s with ten letters = %d %s", tc.name, rec.Code, rec.Body)
		}
	}

	if rec := rig.request(http.MethodPost, "/auth/login", `{"email":"old@example.com","password":"old"}`); rec.Code != http.StatusOK {
		t.Errorf("sign-in with an older, shorter password = %d %s", rec.Code, rec.Body)
	}
}

// #688: the server refuses a short password for the first admin, so the installer says it before it
// changes anything.
func TestTheInstallerRefusesAShortPassword(t *testing.T) {
	out, code := runInstaller(t, t.TempDir(), "--password", "ninechars")
	if code != 1 || !strings.Contains(out, "at least 10 characters") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
	if out, _ := runInstaller(t, t.TempDir(), "--password", "tenletters"); strings.Contains(out, "at least 10 characters") {
		t.Errorf("ten letters were refused:\n%s", out)
	}

	// With a database the password is not used, so a script that updates or repairs goes on.
	installed := t.TempDir()
	if err := os.MkdirAll(filepath.Join(installed, "data", "sqlite"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "data", "sqlite", "tako.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _ := runInstaller(t, installed, "--password", "ninechars"); strings.Contains(out, "at least 10 characters") {
		t.Errorf("an installed server was refused:\n%s", out)
	}
	for password, want := range map[string]string{"": "no", "ninechars": "yes"} {
		if out, err := installerLib(t, fmt.Sprintf(`TAKO_DIR=%q; admin_password_ok %q && echo yes || echo no`, installed, password)); err != nil || strings.TrimSpace(out) != want {
			t.Errorf("installed server with %q = %q (%v), want %s", password, out, err, want)
		}
	}
}
