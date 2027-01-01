package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestResetUserPassword(t *testing.T) {
	db, err := OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := SeedDefaultAdmin(ctx, db, "admin@example.com", "old-password"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, id := range []string{"s1", "s2"} {
		_, err := db.Exec(`INSERT INTO user_sessions (id, token_hash, user_id, created_at, last_seen_at, expires_at) VALUES (?, ?, 'usr_admin', ?, ?, ?)`,
			id, "hash-"+id, now, now, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
	}

	// #441: a passkey signs in without the password.
	if _, err := db.Exec(`INSERT INTO user_passkeys (id, user_id, credential_id, credential, name) VALUES ('pk', 'usr_admin', 'c', '{}', 'planted')`); err != nil {
		t.Fatal(err)
	}

	if _, err := ResetUserPassword(ctx, db, "admin@example.com", "ninechars"); err == nil || !strings.Contains(err.Error(), "at least 10 characters") {
		t.Fatalf("a short password must be refused, got %v", err)
	}
	if _, err := ResetUserPassword(ctx, db, "nobody@example.com", "long-enough-pass"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}

	revoked, err := ResetUserPassword(ctx, db, "admin@example.com", "long-enough-pass")
	if err != nil {
		t.Fatal(err)
	}
	if revoked != 2 {
		t.Errorf("expected 2 sessions revoked, got %d", revoked)
	}
	var hash string
	_ = db.QueryRow(`SELECT password_hash FROM users WHERE id = 'usr_admin'`).Scan(&hash)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte("long-enough-pass")) != nil {
		t.Error("new password does not match the stored hash")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte("old-password")) == nil {
		t.Error("old password still works")
	}
	var sessions, audits, passkeys int
	_ = db.QueryRow(`SELECT COUNT(*) FROM user_passkeys`).Scan(&passkeys)
	if passkeys != 0 {
		t.Error("the passkey still signs in after the reset")
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM user_sessions WHERE user_id = 'usr_admin'`).Scan(&sessions)
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action = 'reset_password' AND target_id = 'usr_admin'`).Scan(&audits)
	if sessions != 0 || audits != 1 {
		t.Errorf("expected 0 sessions and 1 audit row, got %d and %d", sessions, audits)
	}
}

// #440: without a password the first admin got one that is in the source.
func TestTheFirstAdminNeedsAPasswordOfItsOwn(t *testing.T) {
	db, err := OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, password := range []string{"", "admin123456", "password123"} {
		if err := SeedDefaultAdmin(ctx, db, "", password); !errors.Is(err, ErrNoAdminPassword) {
			t.Errorf("password %q: err = %v", password, err)
		}
	}
	// #688
	if err := SeedDefaultAdmin(ctx, db, "", "ninechars"); err == nil || !strings.Contains(err.Error(), "at least 10 characters") {
		t.Errorf("a short password for the first admin: err = %v", err)
	}
	if err := SeedDefaultAdmin(ctx, db, "", "one of its own"); err != nil {
		t.Fatal(err)
	}
	// An installation that has users needs none any more.
	if err := SeedDefaultAdmin(ctx, db, "", ""); err != nil {
		t.Fatal(err)
	}
}
