package api

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// Passkeys are real WebAuthn credentials. Every ceremony starts with a challenge the server makes,
// holds in memory and lets through once, within passkeyChallengeTTL. Registration stores the public
// key under the user who registered it. Login checks the authenticator's signature against that key
// and gives the session to the credential's owner.
//
// No authenticator attachment is requested, so the browser offers platform keys, security keys and
// password managers such as Bitwarden alike.

const passkeyChallengeTTL = 5 * time.Minute

// PasskeyItem is a passkey as the console lists it. Credential ids never leave the server.
type PasskeyItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
}

type passkeyChallenge struct {
	session webauthn.SessionData
	userID  string // set for registration, empty for login
	rpID    string
	origin  string
	expires time.Time
}

// passkeyChallenges holds ceremonies in flight. A restart drops them, which only costs a retry.
type passkeyChallenges struct {
	mu    sync.Mutex
	items map[string]passkeyChallenge
}

var globalPasskeyChallenges = &passkeyChallenges{items: map[string]passkeyChallenge{}}

func (c *passkeyChallenges) put(ch passkeyChallenge) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for id, old := range c.items {
		if now.After(old.expires) {
			delete(c.items, id)
		}
	}
	id := randomHexID(24)
	ch.expires = now.Add(passkeyChallengeTTL)
	c.items[id] = ch
	return id
}

// take removes and returns the challenge, so each can be used once.
func (c *passkeyChallenges) take(id string) (passkeyChallenge, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.items[id]
	delete(c.items, id)
	if !ok || time.Now().After(ch.expires) {
		return passkeyChallenge{}, false
	}
	return ch, true
}

// passkeyRelyingParty reads the site the browser is on from its Origin header. The authenticator
// signs for that site only, so a request claiming another origin cannot use these credentials.
func passkeyRelyingParty(r *http.Request) (rpID, origin string, err error) {
	raw := r.Header.Get("Origin")
	u, perr := url.Parse(raw)
	if raw == "" || perr != nil || u.Host == "" {
		return "", "", errors.New("Origin header is required for passkeys")
	}
	local := u.Hostname() == "localhost" || strings.HasSuffix(u.Hostname(), ".localhost")
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", "", errors.New("passkeys need HTTPS")
	}
	return u.Hostname(), u.Scheme + "://" + u.Host, nil
}

func newPasskeyWebAuthn(rpID, origin string) (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: "Tako",
		RPOrigins:     []string{origin},
	})
}

// passkeyUser adapts a console user and their stored credentials to the WebAuthn library.
type passkeyUser struct {
	user  db.User
	creds []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return []byte(u.user.ID) }
func (u passkeyUser) WebAuthnName() string                       { return u.user.Email }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.user.Name }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func encodeCredentialID(id []byte) string { return base64.RawURLEncoding.EncodeToString(id) }

func loadPasskeyUser(ctx context.Context, orch *orchestrator.Orchestrator, user db.User) (passkeyUser, error) {
	rows, err := orch.DB().QueryContext(ctx, `SELECT credential FROM user_passkeys WHERE user_id = ?`, user.ID)
	if err != nil {
		return passkeyUser{}, err
	}
	defer rows.Close()
	pu := passkeyUser{user: user}
	for rows.Next() {
		var raw string
		var c webauthn.Credential
		if err := rows.Scan(&raw); err != nil {
			return passkeyUser{}, err
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			continue
		}
		pu.creds = append(pu.creds, c)
	}
	return pu, rows.Err()
}

func respondPasskeyError(w http.ResponseWriter, status int, msg string) {
	RespondError(w, status, msg)
}

// POST /auth/passkeys/options starts registering a passkey for the signed-in user.
func handlePasskeyRegisterOptions(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			respondPasskeyError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		rpID, origin, err := passkeyRelyingParty(r)
		if err != nil {
			respondPasskeyError(w, http.StatusBadRequest, err.Error())
			return
		}
		wa, err := newPasskeyWebAuthn(rpID, origin)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "passkeys are not available")
			return
		}
		pu, err := loadPasskeyUser(r.Context(), orch, user)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "failed to load passkeys")
			return
		}
		exclude := make([]protocol.CredentialDescriptor, 0, len(pu.creds))
		for _, c := range pu.creds {
			exclude = append(exclude, c.Descriptor())
		}
		creation, session, err := wa.BeginRegistration(pu,
			webauthn.WithExclusions(exclude),
			// Discoverable, so login needs no username, and no attachment, so every kind of
			// authenticator is offered.
			webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
				RequireResidentKey: protocol.ResidentKeyRequired(),
				ResidentKey:        protocol.ResidentKeyRequirementRequired,
				UserVerification:   protocol.VerificationPreferred,
			}),
		)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "failed to start passkey registration")
			return
		}
		id := globalPasskeyChallenges.put(passkeyChallenge{session: *session, userID: user.ID, rpID: rpID, origin: origin})
		RespondJSON(w, http.StatusOK, map[string]any{"sessionId": id, "options": creation})
	}
}

// POST /auth/passkeys finishes registration and stores the verified public key.
func handleAddPasskey(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			respondPasskeyError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		var req struct {
			SessionID  string          `json:"sessionId"`
			Name       string          `json:"name"`
			Credential json.RawMessage `json:"credential"`
		}
		if err := DecodeJSON(r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
			respondPasskeyError(w, http.StatusBadRequest, "Passkey name is required")
			return
		}
		ch, ok := globalPasskeyChallenges.take(req.SessionID)
		if !ok || ch.userID != user.ID {
			respondPasskeyError(w, http.StatusBadRequest, "Passkey request expired. Start again.")
			return
		}
		wa, err := newPasskeyWebAuthn(ch.rpID, ch.origin)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "passkeys are not available")
			return
		}
		parsed, err := protocol.ParseCredentialCreationResponseBytes(req.Credential)
		if err != nil {
			respondPasskeyError(w, http.StatusBadRequest, "Invalid passkey response")
			return
		}
		pu, err := loadPasskeyUser(r.Context(), orch, user)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "failed to load passkeys")
			return
		}
		cred, err := wa.CreateCredential(pu, ch.session, parsed)
		if err != nil {
			respondPasskeyError(w, http.StatusBadRequest, "Passkey could not be verified")
			return
		}
		raw, err := json.Marshal(cred)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "failed to store passkey")
			return
		}
		item := PasskeyItem{ID: "pk-" + randomHexID(8), Name: strings.TrimSpace(req.Name), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
		if _, err := orch.DB().ExecContext(r.Context(),
			`INSERT INTO user_passkeys (id, user_id, credential_id, credential, name) VALUES (?, ?, ?, ?, ?)`,
			item.ID, user.ID, encodeCredentialID(cred.ID), string(raw), item.Name); err != nil {
			respondPasskeyError(w, http.StatusConflict, "This passkey is already registered")
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "add_passkey", TargetType: "user", TargetID: user.ID, TargetName: user.Email,
			Metadata: map[string]interface{}{"name": item.Name},
		})
		RespondJSON(w, http.StatusCreated, item)
	}
}

// GET /auth/passkeys lists the signed-in user's passkeys and nobody else's.
func handleGetPasskeys(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			respondPasskeyError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		rows, err := orch.DB().QueryContext(r.Context(),
			`SELECT id, name, created_at, last_used_at FROM user_passkeys WHERE user_id = ? ORDER BY created_at, id`, user.ID)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "failed to list passkeys")
			return
		}
		defer rows.Close()
		items := []PasskeyItem{}
		for rows.Next() {
			var it PasskeyItem
			var created time.Time
			var used sql.NullTime
			if err := rows.Scan(&it.ID, &it.Name, &created, &used); err != nil {
				continue
			}
			it.CreatedAt = created.UTC().Format(time.RFC3339)
			if used.Valid {
				it.LastUsedAt = used.Time.UTC().Format(time.RFC3339)
			}
			items = append(items, it)
		}
		RespondJSON(w, http.StatusOK, items)
	}
}

// DELETE /auth/passkeys/{id} removes one of the signed-in user's passkeys.
func handleDeletePasskey(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			respondPasskeyError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		res, err := orch.DB().ExecContext(r.Context(),
			`DELETE FROM user_passkeys WHERE id = ? AND user_id = ?`, chi.URLParam(r, "id"), user.ID)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "failed to remove passkey")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			respondPasskeyError(w, http.StatusNotFound, "passkey not found")
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "remove_passkey", TargetType: "user", TargetID: user.ID, TargetName: user.Email,
		})
		RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
	}
}

// POST /auth/passkey/login/options starts a login without asking who is signing in: the
// authenticator picks one of its credentials for this site and says whose it is.
func handlePasskeyLoginOptions(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rpID, origin, err := passkeyRelyingParty(r)
		if err != nil {
			respondPasskeyError(w, http.StatusBadRequest, err.Error())
			return
		}
		wa, err := newPasskeyWebAuthn(rpID, origin)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "passkeys are not available")
			return
		}
		// A passkey login skips the 2FA code, so it must prove the person was present.
		assertion, session, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "failed to start passkey login")
			return
		}
		id := globalPasskeyChallenges.put(passkeyChallenge{session: *session, rpID: rpID, origin: origin})
		RespondJSON(w, http.StatusOK, map[string]any{"sessionId": id, "options": assertion})
	}
}

// POST /auth/passkey/login checks the signed assertion against the stored public key.
func handlePasskeyLogin(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clientIP := extractRequestIP(r)
		ipKey := "ip:" + clientIP
		if globalIPLoginTracker.isBlocked(ipKey) {
			respondPasskeyError(w, http.StatusTooManyRequests, "Too many failed login attempts. Please try again later.")
			return
		}
		fail := func() {
			globalIPLoginTracker.recordFailure(ipKey)
			respondPasskeyError(w, http.StatusUnauthorized, "Passkey sign-in failed")
		}

		var req struct {
			SessionID  string          `json:"sessionId"`
			Credential json.RawMessage `json:"credential"`
		}
		if err := DecodeJSON(r, &req); err != nil || len(req.Credential) == 0 {
			respondPasskeyError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		ch, ok := globalPasskeyChallenges.take(req.SessionID)
		if !ok || ch.userID != "" {
			fail()
			return
		}
		wa, err := newPasskeyWebAuthn(ch.rpID, ch.origin)
		if err != nil {
			respondPasskeyError(w, http.StatusInternalServerError, "passkeys are not available")
			return
		}
		parsed, err := protocol.ParseCredentialRequestResponseBytes(req.Credential)
		if err != nil {
			fail()
			return
		}

		var owner passkeyUser
		lookup := func(rawID, userHandle []byte) (webauthn.User, error) {
			var userID string
			err := orch.DB().QueryRowContext(r.Context(),
				`SELECT user_id FROM user_passkeys WHERE credential_id = ?`, encodeCredentialID(rawID)).Scan(&userID)
			if err != nil {
				return nil, errors.New("unknown credential")
			}
			// The handle the authenticator stored must name the same user.
			if string(userHandle) != userID {
				return nil, errors.New("credential does not belong to that user")
			}
			u, err := orch.Queries().GetUserByID(r.Context(), userID)
			if err != nil {
				return nil, err
			}
			pu, err := loadPasskeyUser(r.Context(), orch, u)
			if err != nil {
				return nil, err
			}
			owner = pu
			return pu, nil
		}
		_, cred, err := wa.ValidatePasskeyLogin(lookup, ch.session, parsed)
		if err != nil || owner.user.ID == "" {
			fail()
			return
		}

		// Keep the signature counter and flags the library updated.
		if raw, mErr := json.Marshal(cred); mErr == nil {
			_, _ = orch.DB().ExecContext(r.Context(),
				`UPDATE user_passkeys SET credential = ?, last_used_at = CURRENT_TIMESTAMP WHERE credential_id = ?`,
				string(raw), encodeCredentialID(cred.ID))
		}

		user := owner.user
		token := "tako_tk_" + randomHexID(24)
		orch.RegisterUserSession(token, user, sessionMeta(r))
		setSessionCookie(w, r, token)
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			ActorID: user.ID, ActorName: user.Name, ActorEmail: user.Email,
			Action: "login_passkey", TargetType: "user", TargetID: user.ID, TargetName: user.Email,
		})

		avatar := ""
		if user.AvatarUrl.Valid {
			avatar = user.AvatarUrl.String
		}
		_, twoFactorEnabled := loadUser2FA(r.Context(), orch, user.ID)
		RespondJSON(w, http.StatusOK, LoginResponse{
			Token: token,
			User: AuthUserResponse{
				ID: user.ID, Name: user.Name, Email: user.Email, Role: user.Role, AvatarURL: avatar,
				TwoFactorEnabled: twoFactorEnabled, CreatedAt: user.CreatedAt.Format(time.RFC3339),
				Handle: user.Handle, Timezone: user.Timezone,
			},
		})
	}
}
