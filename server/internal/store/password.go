package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// MinPasswordLength is the shortest new password of an account. The console and install.sh have the same.
const MinPasswordLength = 10

// PasswordCost is the bcrypt cost of the passwords of accounts. Only tests lower it.
var PasswordCost = bcrypt.DefaultCost

// ErrUserNotFound is returned when no account has the given email.
var ErrUserNotFound = errors.New("no user with that email")

// CheckNewPassword refuses a password that is too short or public. Signing in does not ask it, so that
// an older, shorter password keeps working.
func CheckNewPassword(password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return fmt.Errorf("the password needs at least %d characters", MinPasswordLength)
	}
	if IsPublicPassword(password) {
		return ErrPublicPassword
	}
	return nil
}

// ResetUserPassword sets a new password for the account with email, signs it out everywhere by
// deleting all its sessions and passkeys, and records the reset in the audit log. It returns how many sessions
// were revoked. It talks to the database directly, so it works while the server is stopped or running.
func ResetUserPassword(ctx context.Context, database *sql.DB, email, password string) (int64, error) {
	if err := CheckNewPassword(password); err != nil {
		return 0, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), PasswordCost)
	if err != nil {
		return 0, fmt.Errorf("hash password: %w", err)
	}

	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var id, name string
	if err := tx.QueryRowContext(ctx, `SELECT id, name FROM users WHERE email = ?`, email).Scan(&id, &name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrUserNotFound
		}
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, string(hash), id); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ?`, id)
	if err != nil {
		return 0, err
	}
	revoked, _ := res.RowsAffected()
	// A passkey signs in without the password, so whoever added one would stay in.
	if res, err = tx.ExecContext(ctx, `DELETE FROM user_passkeys WHERE user_id = ?`, id); err != nil {
		return 0, err
	}
	passkeys, _ := res.RowsAffected()

	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_logs (id, actor_id, actor_name, actor_email, action, target_type, target_id, target_name, metadata, ip_address)
		VALUES (?, 'cli', 'tako-server CLI', '', 'reset_password', 'user', ?, ?, ?, '127.0.0.1')`,
		fmt.Sprintf("aud_%d", time.Now().UnixNano()), id, name, fmt.Sprintf(`{"sessionsRevoked":%d,"passkeysRemoved":%d}`, revoked, passkeys)); err != nil {
		return 0, err
	}
	return revoked, tx.Commit()
}
