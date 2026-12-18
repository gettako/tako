package orchestrator

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// SessionLifetime is how long a console login lasts, and the lifetime of its cookie.
const SessionLifetime = 24 * time.Hour

// touchInterval bounds how often a session's last-seen time is written.
const touchInterval = time.Minute

// UserSession represents an authenticated console user session with role and expiration timestamp.
type UserSession struct {
	ID        string // public handle, safe to show and to revoke by
	Token     string // set only on the Register call that created it
	UserID    string
	UserRole  string
	IPAddress string
	UserAgent string
	CreatedAt time.Time
	LastSeen  time.Time
	ExpiresAt time.Time
}

// SessionMeta is what the session list shows about where a login came from.
type SessionMeta struct {
	IPAddress string
	UserAgent string
}

// SessionStore keeps console sessions in SQLite so they survive a restart. The bearer token is
// never stored, only its SHA-256, and revoking a session deletes its row.
type SessionStore struct {
	db *sql.DB
}

// NewSessionStore creates a SessionStore over database.
func NewSessionStore(database *sql.DB) *SessionStore {
	return &SessionStore{db: database}
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newSessionID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "sess-" + hex.EncodeToString(b)
}

// Register stores a new authenticated session for user, valid for SessionLifetime.
func (s *SessionStore) Register(token string, user db.User, meta ...SessionMeta) UserSession {
	now := time.Now().UTC()
	sess := UserSession{ID: newSessionID(), Token: token, UserID: user.ID, UserRole: user.Role, CreatedAt: now, LastSeen: now, ExpiresAt: now.Add(SessionLifetime)}
	if len(meta) > 0 {
		sess.IPAddress, sess.UserAgent = meta[0].IPAddress, meta[0].UserAgent
	}
	_, _ = s.db.Exec(`INSERT INTO user_sessions (id, token_hash, user_id, ip_address, user_agent, created_at, last_seen_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.ID, hashToken(token), sess.UserID, sess.IPAddress, sess.UserAgent, now, now, sess.ExpiresAt)
	return sess
}

// Get looks up a session by token, returning false if missing, revoked or expired. The role is the
// user's current one, so a role change applies to sessions already open.
func (s *SessionStore) Get(token string) (UserSession, bool) {
	var sess UserSession
	err := s.db.QueryRow(`SELECT s.id, s.user_id, u.role, s.ip_address, s.user_agent, s.created_at, s.last_seen_at, s.expires_at
		FROM user_sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`, hashToken(token)).
		Scan(&sess.ID, &sess.UserID, &sess.UserRole, &sess.IPAddress, &sess.UserAgent, &sess.CreatedAt, &sess.LastSeen, &sess.ExpiresAt)
	if err != nil {
		return UserSession{}, false
	}
	now := time.Now().UTC()
	if now.After(sess.ExpiresAt) {
		s.Revoke(token)
		return UserSession{}, false
	}
	if now.Sub(sess.LastSeen) > touchInterval {
		_, _ = s.db.Exec(`UPDATE user_sessions SET last_seen_at = ? WHERE id = ?`, now, sess.ID)
		sess.LastSeen = now
	}
	return sess, true
}

// Revoke deletes the session behind token, on logout.
func (s *SessionStore) Revoke(token string) {
	_, _ = s.db.Exec(`DELETE FROM user_sessions WHERE token_hash = ?`, hashToken(token))
}

// RevokeOtherForUser revokes every session of userID except the one behind keepToken.
func (s *SessionStore) RevokeOtherForUser(userID, keepToken string) int {
	res, err := s.db.Exec(`DELETE FROM user_sessions WHERE user_id = ? AND token_hash != ?`, userID, hashToken(keepToken))
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return int(n)
}

// RevokeByID revokes one of userID's sessions by its public id, and says whether it existed.
func (s *SessionStore) RevokeByID(userID, id string) bool {
	res, err := s.db.Exec(`DELETE FROM user_sessions WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// ListForUser returns userID's live sessions, most recently active first.
func (s *SessionStore) ListForUser(ctx context.Context, userID string) ([]UserSession, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, user_id, ip_address, user_agent, created_at, last_seen_at, expires_at
		FROM user_sessions WHERE user_id = ? AND expires_at > ? ORDER BY last_seen_at DESC`, userID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserSession
	for rows.Next() {
		var sess UserSession
		if err := rows.Scan(&sess.ID, &sess.UserID, &sess.IPAddress, &sess.UserAgent, &sess.CreatedAt, &sess.LastSeen, &sess.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

// PruneExpired deletes every session past its expiry.
func (s *SessionStore) PruneExpired() int {
	res, err := s.db.Exec(`DELETE FROM user_sessions WHERE expires_at <= ?`, time.Now().UTC())
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return int(n)
}
