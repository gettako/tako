package main

import (
	"bytes"
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"gettako.dev/tako/internal/store"
)

func TestRunCLI_ResetPasswordGenerate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "tako.db")
	t.Setenv("TAKO_DB_PATH", dbPath)
	db, err := store.OpenDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := store.SeedDefaultAdmin(context.Background(), db, "admin@example.com", "old-password"); err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var out, errOut bytes.Buffer
	if code := runCLI([]string{"user", "reset-password", "admin@example.com", "--generate"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	m := regexp.MustCompile(`New password: (\S+)`).FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("generated password not printed: %q", out.String())
	}
	var hash string
	_ = db.QueryRow(`SELECT password_hash FROM users WHERE email = 'admin@example.com'`).Scan(&hash)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(m[1])) != nil {
		t.Error("printed password does not match the stored hash")
	}

	out.Reset()
	errOut.Reset()
	if code := runCLI([]string{"user", "reset-password", "nobody@example.com", "--generate"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "no user") {
		t.Errorf("unknown email: code %d, stderr %q", code, errOut.String())
	}
}

func TestRunCLI_Usage(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"user"}, {"user", "reset-password"}, {"user", "reset-password", "a@b.c", "--bogus"}} {
		var out, errOut bytes.Buffer
		if code := runCLI(args, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "Usage") {
			t.Errorf("%v: code %d, stderr %q", args, code, errOut.String())
		}
	}
}
