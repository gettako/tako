package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
)

// loginAttemptTracker tracks failed authentication attempts to protect against brute-force attacks.
type loginAttemptTracker struct {
	mu          sync.Mutex
	attempts    map[string][]time.Time
	maxAttempts int
	window      time.Duration
}

var (
	globalLoginTracker   = newLoginAttemptTracker(10, 15*time.Minute)
	globalIPLoginTracker = newLoginAttemptTracker(50, 15*time.Minute)
)

// newLoginAttemptTracker creates a rate limiter for tracking login attempts per IP or username.
// It lives in memory on purpose: a restart resets the counters, which only ever loosens a lockout.
func newLoginAttemptTracker(maxAttempts int, window time.Duration) *loginAttemptTracker {
	return &loginAttemptTracker{
		attempts:    make(map[string][]time.Time),
		maxAttempts: maxAttempts,
		window:      window,
	}
}

func (t *loginAttemptTracker) isBlocked(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-t.window)

	var valid []time.Time
	for _, ts := range t.attempts[key] {
		if ts.After(cutoff) {
			valid = append(valid, ts)
		}
	}
	if len(valid) == 0 {
		delete(t.attempts, key)
		return false
	}
	t.attempts[key] = valid
	return len(valid) >= t.maxAttempts
}

func (t *loginAttemptTracker) cleanup(now time.Time) {
	cutoff := now.Add(-t.window)
	for k, timestamps := range t.attempts {
		var valid []time.Time
		for _, ts := range timestamps {
			if ts.After(cutoff) {
				valid = append(valid, ts)
			}
		}
		if len(valid) == 0 {
			delete(t.attempts, k)
		} else {
			t.attempts[k] = valid
		}
	}
}

func (t *loginAttemptTracker) recordFailure(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	if len(t.attempts) > 100 {
		t.cleanup(now)
	}

	cutoff := now.Add(-t.window)

	var valid []time.Time
	for _, ts := range t.attempts[key] {
		if ts.After(cutoff) {
			valid = append(valid, ts)
		}
	}
	valid = append(valid, now)
	t.attempts[key] = valid
}

func (t *loginAttemptTracker) reset(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.attempts, key)
}

// LoginRequest holds user credentials submitted during login.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	TOTPCode string `json:"totpCode,omitempty"`
	Code     string `json:"code,omitempty"`
}

// AuthUserResponse represents public profile attributes of an authenticated user.
type AuthUserResponse struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Email            string `json:"email"`
	Role             string `json:"role"`
	AvatarURL        string `json:"avatarUrl,omitempty"`
	TwoFactorEnabled bool   `json:"twoFactorEnabled"`
	CreatedAt        string `json:"createdAt,omitempty"`
	Handle           string `json:"handle"`
	Timezone         string `json:"timezone"`
}

// LoginResponse contains the issued bearer session token and user profile.
type LoginResponse struct {
	Token string           `json:"token"`
	User  AuthUserResponse `json:"user"`
}

type UpdateProfileRequest struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatarUrl,omitempty"`
	// Handle and Timezone stay as they are when left out.
	Handle   *string `json:"handle,omitempty"`
	Timezone *string `json:"timezone,omitempty"`
	// Needed when the email changes, because that is what signs in.
	Password string `json:"password,omitempty"`
	Code     string `json:"code,omitempty"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

type TwoFASetting struct {
	Enabled       bool     `json:"enabled"`
	Code          string   `json:"code,omitempty"`
	Password      string   `json:"password,omitempty"`
	Secret        string   `json:"secret,omitempty"`
	RecoveryCodes []string `json:"recoveryCodes,omitempty"`
}

type storedUser2FA struct {
	Enabled    bool   `json:"enabled"`
	SecretEnc  string `json:"secretEnc,omitempty"`
	PendingEnc string `json:"pendingEnc,omitempty"`
}

type SessionItem struct {
	ID         string `json:"id"`
	UserID     string `json:"userId"`
	IPAddress  string `json:"ipAddress"`
	UserAgent  string `json:"userAgent"`
	Device     string `json:"device"`
	Location   string `json:"location"`
	Current    bool   `json:"current"`
	LastActive string `json:"lastActive"`
}

const sessionCookieName = "tako_session"

// setSessionCookie stores the bearer token in an HttpOnly same-site cookie so
// browser requests through the console proxy are authenticated without
// exposing the token to client-side JavaScript.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(orchestrator.SessionLifetime.Seconds()),
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

// extractAuthToken reads the session from a header or the cookie. Never from the URL, which is logged.
func extractAuthToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			return strings.TrimSpace(auth[7:])
		}
		return strings.TrimSpace(auth)
	}
	if c, err := r.Cookie("tako_session"); err == nil && c.Value != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func resolveAuthUser(r *http.Request, orch *orchestrator.Orchestrator) (db.User, error) {
	if u, ok := GetUserFromContext(r.Context()); ok {
		return u, nil
	}
	token := extractAuthToken(r)
	if token != "" {
		if sess, ok := orch.GetUserSession(token); ok {
			if u, err := orch.Queries().GetUserByID(r.Context(), sess.UserID); err == nil {
				return u, nil
			}
		}
	}
	return db.User{}, fmt.Errorf("unauthenticated")
}

func registerAuthRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/auth", func(r chi.Router) {
		// Public auth endpoints
		r.Post("/login", handleLogin(orch))
		r.Post("/passkey/login/options", handlePasskeyLoginOptions(orch))
		r.Post("/passkey/login", handlePasskeyLogin(orch))
		r.Post("/invite/accept", handleAcceptInvite(orch))
		r.Post("/logout", handleLogout(orch))

		// Protected auth endpoints
		r.Group(func(r chi.Router) {
			r.Use(Authenticate(orch))

			r.Get("/me", handleGetMe(orch))
			r.Put("/profile", handleUpdateProfile(orch))
			r.Put("/password", handleChangePassword(orch))
			r.Post("/2fa/setup", handleSetup2FA(orch))
			r.Put("/2fa", handleUpdate2FA(orch))
			r.Get("/passkeys", handleGetPasskeys(orch))
			r.Post("/passkeys/options", handlePasskeyRegisterOptions(orch))
			r.Post("/passkeys", handleAddPasskey(orch))
			r.Delete("/passkeys/{id}", handleDeletePasskey(orch))
			r.Get("/sessions", handleGetSessions(orch))
			r.Delete("/sessions/{id}", handleDeleteSession(orch))
			r.Post("/sessions/revoke-others", handleRevokeOtherSessions(orch))
			r.Put("/avatar", handleUploadAvatar(orch))
			r.Delete("/avatar", handleDeleteAvatar(orch))
			r.Get("/users/{id}/avatar", handleGetAvatar(orch))
			r.Delete("/users/{id}/avatar", handleDeleteAvatar(orch))
			r.Get("/users", handleListUsers(orch))
			r.With(RequireAdmin).Post("/users", handleCreateUser(orch))
			r.With(RequireAdmin).Post("/invites/{id}/email", handleSendInvite(orch))
			r.With(RequireAdmin).Put("/users/{id}/role", handleUpdateUserRole(orch))
			r.With(RequireAdmin).Delete("/users/{id}", handleDeleteUser(orch))
		})
	})
}

func handleLogin(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req LoginRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"Invalid request payload"}`, http.StatusBadRequest)
			return
		}

		req.Email = strings.TrimSpace(req.Email)
		if req.Email == "" || req.Password == "" {
			http.Error(w, `{"error":"Email and password are required"}`, http.StatusBadRequest)
			return
		}

		clientIP := extractRequestIP(r)
		rateLimitKey := clientIP + ":" + strings.ToLower(req.Email)
		ipLimitKey := "ip:" + clientIP
		if globalLoginTracker.isBlocked(rateLimitKey) || globalIPLoginTracker.isBlocked(ipLimitKey) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Too many failed login attempts. Please try again later."})
			return
		}

		user, err := orch.Queries().GetUserByEmail(r.Context(), req.Email)
		if err != nil {
			globalLoginTracker.recordFailure(rateLimitKey)
			globalIPLoginTracker.recordFailure(ipLimitKey)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid email or password"})
			return
		}

		if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
			globalLoginTracker.recordFailure(rateLimitKey)
			globalIPLoginTracker.recordFailure(ipLimitKey)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid email or password"})
			return
		}

		// Anyone can read it in the source, so whoever comes with it may not be the owner. A change of the
		// password after signing in would let that person keep the account (#464).
		if store.IsPublicPassword(req.Password) {
			log.Printf("[tako-server] refused a sign-in to %s: its password is a public default. Set a new one with: tako user reset-password %s", user.Email, user.Email)
			RespondError(w, http.StatusForbidden, "This password is public: it was a default of Tako, so it no longer signs in. Set a new one on the server with: tako user reset-password "+user.Email)
			return
		}

		twoFAState, twoFactorEnabled, err := loadUser2FA(r.Context(), orch, user.ID)
		if err != nil {
			refuseUnread2FA(w, err)
			return
		}
		if twoFactorEnabled {
			totpCode := strings.TrimSpace(req.TOTPCode)
			if totpCode == "" {
				totpCode = strings.TrimSpace(req.Code)
			}
			if totpCode == "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{"requiresTwoFactor": true})
				return
			}
			secret, decErr := security.Decrypt(twoFAState.SecretEnc)
			if decErr != nil || !security.UseTOTPCode(secret, totpCode, time.Now()) {
				globalLoginTracker.recordFailure(rateLimitKey)
				globalIPLoginTracker.recordFailure(ipLimitKey)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid two-factor authentication code"})
				return
			}
		}

		globalLoginTracker.reset(rateLimitKey)

		token := "tako_tk_" + randomHexID(24)
		orch.RegisterUserSession(token, user, sessionMeta(r))
		setSessionCookie(w, r, token)

		avatar := userAvatarURL(r.Context(), orch, user.ID, user.AvatarUrl.String)

		resp := LoginResponse{
			Token: token,
			User: AuthUserResponse{
				ID:               user.ID,
				Name:             user.Name,
				Email:            user.Email,
				Role:             user.Role,
				AvatarURL:        avatar,
				TwoFactorEnabled: twoFactorEnabled,
				CreatedAt:        user.CreatedAt.Format(time.RFC3339),
				Handle:           user.Handle,
				Timezone:         user.Timezone,
			},
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func handleLogout(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := extractAuthToken(r)
		if token != "" {
			orch.RevokeUserSession(token)
		}
		clearSessionCookie(w, r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
	}
}

func user2FAKey(userID string) string {
	return "user_2fa_" + userID
}

// loadUser2FA returns the stored 2FA state of a user and whether it is on. After an error nobody knows
// that, so the caller must not go on as if it were off.
func loadUser2FA(ctx context.Context, orch *orchestrator.Orchestrator, userID string) (storedUser2FA, bool, error) {
	var st storedUser2FA
	s, err := orch.Queries().GetSetting(ctx, user2FAKey(userID))
	if errors.Is(err, sql.ErrNoRows) || err == nil && s.Value == "" {
		return st, false, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(s.Value), &st)
	}
	if err != nil {
		return storedUser2FA{}, false, fmt.Errorf("read the 2fa setting of user %s: %w", userID, err)
	}
	return st, st.Enabled && st.SecretEnc != "", nil
}

// refuseUnread2FA answers a request that depends on a 2FA setting that could not be read.
func refuseUnread2FA(w http.ResponseWriter, err error) {
	log.Printf("[tako-server] %v", err)
	RespondError(w, http.StatusInternalServerError, "could not read the two-factor setting: try again later")
}

func saveUser2FA(ctx context.Context, orch *orchestrator.Orchestrator, userID string, st storedUser2FA) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   user2FAKey(userID),
		Value: string(data),
	})
	return err
}

// isUser2FAEnabled is only for showing the state. Whatever depends on it calls loadUser2FA.
func isUser2FAEnabled(ctx context.Context, orch *orchestrator.Orchestrator, userID string) bool {
	_, enabled, err := loadUser2FA(ctx, orch, userID)
	if err != nil {
		log.Printf("[tako-server] %v", err)
	}
	return enabled
}

func handleGetMe(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			http.Error(w, `{"error":"No authenticated user"}`, http.StatusUnauthorized)
			return
		}

		avatar := userAvatarURL(r.Context(), orch, user.ID, user.AvatarUrl.String)

		twoFactorEnabled := isUser2FAEnabled(r.Context(), orch, user.ID)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"authenticated": true,
			"user": AuthUserResponse{
				ID:               user.ID,
				Name:             user.Name,
				Email:            user.Email,
				Role:             user.Role,
				AvatarURL:        avatar,
				TwoFactorEnabled: twoFactorEnabled,
				CreatedAt:        user.CreatedAt.Format(time.RFC3339),
				Handle:           user.Handle,
				Timezone:         user.Timezone,
			},
		})
	}
}

func handleUpdateProfile(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req UpdateProfileRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"Invalid request payload"}`, http.StatusBadRequest)
			return
		}

		req.Name = strings.TrimSpace(req.Name)
		req.Email = strings.TrimSpace(req.Email)
		if req.Name == "" || req.Email == "" {
			http.Error(w, `{"error":"Name and email are required"}`, http.StatusBadRequest)
			return
		}

		targetUser, err := resolveAuthUser(r, orch)
		if err != nil {
			http.Error(w, `{"error":"No authenticated user found"}`, http.StatusNotFound)
			return
		}
		emailChanged := req.Email != targetUser.Email
		if emailChanged {
			if addr, err := mail.ParseAddress(req.Email); err != nil || addr.Address != req.Email {
				RespondError(w, http.StatusBadRequest, "enter a valid email address")
				return
			}
			if !checkIdentity(w, r, orch, targetUser, req.Password, req.Code) {
				return
			}
		}
		// The console echoes back the avatar URL it holds. An uploaded avatar is served from
		// our own path and lives in user_avatars, so it is never stored as the external URL.
		storedAvatar := req.AvatarURL
		if strings.HasPrefix(storedAvatar, "/api/v1/auth/users/") {
			storedAvatar = targetUser.AvatarUrl.String
		}
		handle, timezone := targetUser.Handle, targetUser.Timezone
		if req.Handle != nil {
			handle = strings.TrimSpace(*req.Handle)
		}
		if req.Timezone != nil {
			timezone = strings.TrimSpace(*req.Timezone)
		}
		updated, err := orch.Queries().UpdateUserProfile(r.Context(), db.UpdateUserProfileParams{
			ID:    targetUser.ID,
			Name:  req.Name,
			Email: req.Email,
			AvatarUrl: sql.NullString{
				String: storedAvatar,
				Valid:  storedAvatar != "",
			},
			Handle:   handle,
			Timezone: timezone,
		})
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "Failed to update profile: "+err.Error())
			return
		}

		var changes map[string]interface{}
		if emailChanged {
			changes = map[string]interface{}{"emailBefore": targetUser.Email, "email": updated.Email, "sessionsRevoked": orch.RevokeOtherUserSessions(updated.ID, extractAuthToken(r))}
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_profile",
			TargetType: "user",
			TargetID:   updated.ID,
			TargetName: updated.Name,
			Metadata:   changes,
		})

		twoFactorEnabled := isUser2FAEnabled(r.Context(), orch, updated.ID)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(AuthUserResponse{
			ID:               updated.ID,
			Name:             updated.Name,
			Email:            updated.Email,
			Role:             updated.Role,
			AvatarURL:        userAvatarURL(r.Context(), orch, updated.ID, storedAvatar),
			TwoFactorEnabled: twoFactorEnabled,
			CreatedAt:        updated.CreatedAt.Format(time.RFC3339),
			Handle:           updated.Handle,
			Timezone:         updated.Timezone,
		})
	}
}

func handleChangePassword(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req ChangePasswordRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"Invalid request payload"}`, http.StatusBadRequest)
			return
		}

		if req.CurrentPassword == "" || len(req.NewPassword) < 8 {
			http.Error(w, `{"error":"New password must be at least 8 characters"}`, http.StatusBadRequest)
			return
		}

		if store.IsPublicPassword(req.NewPassword) {
			RespondError(w, http.StatusBadRequest, store.ErrPublicPassword.Error())
			return
		}

		targetUser, err := resolveAuthUser(r, orch)
		if err != nil {
			http.Error(w, `{"error":"User not found"}`, http.StatusNotFound)
			return
		}
		dbUser, err := orch.Queries().GetUserByID(r.Context(), targetUser.ID)
		if err != nil {
			http.Error(w, `{"error":"User not found"}`, http.StatusNotFound)
			return
		}

		if err := bcrypt.CompareHashAndPassword([]byte(dbUser.PasswordHash), []byte(req.CurrentPassword)); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Current password is incorrect"})
			return
		}

		newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), store.PasswordCost)
		if err != nil {
			http.Error(w, `{"error":"Failed to hash new password"}`, http.StatusInternalServerError)
			return
		}

		if _, err := orch.Queries().UpdateUserPassword(r.Context(), db.UpdateUserPasswordParams{
			ID:           dbUser.ID,
			PasswordHash: string(newHash),
		}); err != nil {
			http.Error(w, `{"error":"Failed to update password"}`, http.StatusInternalServerError)
			return
		}

		// A stolen or forgotten session must not outlive the password it was opened with.
		revoked := orch.RevokeOtherUserSessions(dbUser.ID, extractAuthToken(r))

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "change_password",
			TargetType: "user",
			TargetID:   dbUser.ID,
			TargetName: dbUser.Name,
			Metadata:   map[string]interface{}{"sessionsRevoked": revoked},
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
	}
}

// confirmIdentity asks for the password, and for a two-factor code when that is on, before a way to
// sign in is added. A session alone may be stolen, and what it adds would outlive it.
func confirmIdentity(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, user db.User) bool {
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "enter your current password")
		return false
	}
	return checkIdentity(w, r, orch, user, req.Password, req.Code)
}

func checkIdentity(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, user db.User, password, code string) bool {
	if password == "" {
		RespondError(w, http.StatusBadRequest, "enter your current password")
		return false
	}
	key := "confirm:" + user.ID
	if globalLoginTracker.isBlocked(key) {
		RespondError(w, http.StatusTooManyRequests, "too many failed attempts: try again later")
		return false
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		globalLoginTracker.recordFailure(key)
		RespondError(w, http.StatusForbidden, "the current password is wrong")
		return false
	}
	st, enabled, err := loadUser2FA(r.Context(), orch, user.ID)
	if err != nil {
		refuseUnread2FA(w, err)
		return false
	}
	if enabled {
		code = strings.TrimSpace(code)
		if code == "" {
			RespondError(w, http.StatusBadRequest, "enter a code from your authenticator app")
			return false
		}
		secret, err := security.Decrypt(st.SecretEnc)
		if err != nil || !security.UseTOTPCode(secret, code, time.Now()) {
			globalLoginTracker.recordFailure(key)
			RespondError(w, http.StatusForbidden, "the two-factor code is wrong or was used already")
			return false
		}
	}
	globalLoginTracker.reset(key)
	return true
}

func handleSetup2FA(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			RespondError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}
		if !confirmIdentity(w, r, orch, user) {
			return
		}

		secret, err := security.GenerateTOTPSecret()
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to generate 2FA secret")
			return
		}

		encSecret, err := security.Encrypt(secret)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to encrypt 2FA secret")
			return
		}

		st, _, err := loadUser2FA(r.Context(), orch, user.ID)
		if err != nil {
			refuseUnread2FA(w, err)
			return
		}
		st.PendingEnc = encSecret
		if err := saveUser2FA(r.Context(), orch, user.ID, st); err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to store pending 2FA secret")
			return
		}

		RespondJSON(w, http.StatusOK, map[string]string{
			"secret":     secret,
			"otpauthUrl": security.BuildOTPAuthURL("Tako", user.Email, secret),
		})
	}
}

func handleUpdate2FA(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			RespondError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}

		var req TwoFASetting
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request payload")
			return
		}

		st, activeEnabled, err := loadUser2FA(r.Context(), orch, user.ID)
		if err != nil {
			refuseUnread2FA(w, err)
			return
		}
		code := strings.TrimSpace(req.Code)

		if req.Enabled {
			if code == "" {
				RespondError(w, http.StatusBadRequest, "verification code is required to enable 2FA")
				return
			}
			if st.PendingEnc == "" {
				RespondError(w, http.StatusBadRequest, "2FA setup not initialized; call POST /api/v1/auth/2fa/setup first")
				return
			}
			pendingSecret, decErr := security.Decrypt(st.PendingEnc)
			if decErr != nil || !security.UseTOTPCode(pendingSecret, code, time.Now()) {
				RespondError(w, http.StatusBadRequest, "invalid 2FA verification code")
				return
			}

			st.Enabled = true
			st.SecretEnc = st.PendingEnc
			st.PendingEnc = ""
			if err := saveUser2FA(r.Context(), orch, user.ID, st); err != nil {
				RespondError(w, http.StatusInternalServerError, "failed to save 2FA status")
				return
			}

			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "enable_2fa",
				TargetType: "user_security",
				TargetID:   user.ID,
				TargetName: user.Email,
			})

			RespondJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"enabled": true,
			})
			return
		}

		// Disabling 2FA requires either a valid TOTP code or the user's current password.
		if code == "" && req.Password == "" {
			RespondError(w, http.StatusBadRequest, "a valid 2FA code or current password is required to disable 2FA")
			return
		}

		verified := false
		if code != "" && activeEnabled {
			if activeSecret, decErr := security.Decrypt(st.SecretEnc); decErr == nil && security.UseTOTPCode(activeSecret, code, time.Now()) {
				verified = true
			}
		}
		if !verified && req.Password != "" {
			if dbUser, uErr := orch.Queries().GetUserByID(r.Context(), user.ID); uErr == nil {
				if bcrypt.CompareHashAndPassword([]byte(dbUser.PasswordHash), []byte(req.Password)) == nil {
					verified = true
				}
			}
		}
		if !verified {
			RespondError(w, http.StatusBadRequest, "invalid verification code or password")
			return
		}

		st.Enabled = false
		st.SecretEnc = ""
		st.PendingEnc = ""
		if err := saveUser2FA(r.Context(), orch, user.ID, st); err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to save 2FA status")
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "disable_2fa",
			TargetType: "user_security",
			TargetID:   user.ID,
			TargetName: user.Email,
		})

		RespondJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"enabled": false,
		})
	}
}

// sessionMeta describes where a login came from, for the session list.
func sessionMeta(r *http.Request) orchestrator.SessionMeta {
	return orchestrator.SessionMeta{IPAddress: extractRequestIP(r), UserAgent: r.UserAgent()}
}

func deviceFromUserAgent(ua string) string {
	switch {
	case strings.Contains(ua, "iPhone"):
		return "iPhone (iOS)"
	case strings.Contains(ua, "Android"):
		return "Android"
	case strings.Contains(ua, "Macintosh"):
		return "MacBook (macOS)"
	case strings.Contains(ua, "Windows"):
		return "PC (Windows)"
	case strings.Contains(ua, "Linux"):
		return "Linux Workstation"
	}
	return "Browser Session"
}

func lastActive(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < 2*time.Minute:
		return "Just now"
	case d < time.Hour:
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	}
	return t.Format("2006-01-02")
}

// handleGetSessions lists the caller's real, revocable login sessions.
func handleGetSessions(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		current, _ := orch.GetUserSession(extractAuthToken(r))
		stored, err := orch.Sessions().ListForUser(r.Context(), user.ID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		sessions := make([]SessionItem, 0, len(stored))
		for _, s := range stored {
			sessions = append(sessions, SessionItem{
				ID:         s.ID,
				UserID:     user.ID,
				IPAddress:  s.IPAddress,
				UserAgent:  s.UserAgent,
				Device:     deviceFromUserAgent(s.UserAgent),
				Location:   s.IPAddress,
				Current:    s.ID == current.ID,
				LastActive: lastActive(s.LastSeen),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(sessions)
	}
}

// handleDeleteSession revokes one of the caller's sessions; its token stops working at once.
func handleDeleteSession(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		id := chi.URLParam(r, "id")
		if id == "" {
			http.Error(w, `{"error":"ID is required"}`, http.StatusBadRequest)
			return
		}
		if !orch.Sessions().RevokeByID(user.ID, id) {
			http.Error(w, `{"error":"Session not found"}`, http.StatusNotFound)
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "revoke_session",
			TargetType: "user_session",
			TargetID:   id,
			TargetName: id,
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
	}
}

func handleRevokeOtherSessions(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		orch.RevokeOtherUserSessions(user.ID, extractAuthToken(r))

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "revoke_all_other_sessions",
			TargetType: "user_session",
			TargetID:   "all_others",
			TargetName: "All other sessions",
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
	}
}

type CreateUserPayload struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password,omitempty"`
	Role     string `json:"role"`
}

type UpdateRolePayload struct {
	Role string `json:"role"`
}

const unknownRoleMessage = "unknown role: use admin or member"

const lastAdminMessage = "this is the only admin: make someone else an admin first"

// anotherAdmin is a condition for changes that take an admin away, so that the check and the change
// are one statement. Its argument is the id of the user who changes.
const anotherAdmin = `(role <> 'admin' OR EXISTS (SELECT 1 FROM users WHERE role = 'admin' AND id <> ?))`

// respondUserNotChanged answers for a change that matched no row: the user does not exist or is the last admin.
func respondUserNotChanged(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, userID string) {
	_, err := orch.Queries().GetUserByID(r.Context(), userID)
	switch {
	case err == nil:
		RespondError(w, http.StatusConflict, lastAdminMessage)
	case errors.Is(err, sql.ErrNoRows):
		RespondError(w, http.StatusNotFound, "user not found")
	default:
		RespondError(w, http.StatusInternalServerError, "failed to read the user: "+err.Error())
	}
}

func knownRole(role string) bool { return role == "admin" || role == "member" }

func handleListUsers(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		users, err := orch.Queries().ListUsers(r.Context())
		if err != nil {
			http.Error(w, `{"error":"Failed to list users"}`, http.StatusInternalServerError)
			return
		}
		type UserResp struct {
			ID               string `json:"id"`
			Name             string `json:"name"`
			Email            string `json:"email"`
			Role             string `json:"role"`
			AvatarURL        string `json:"avatarUrl,omitempty"`
			TwoFactorEnabled bool   `json:"twoFactorEnabled"`
			CreatedAt        string `json:"createdAt"`
		}
		resp := make([]UserResp, 0, len(users))
		versions := avatarVersions(r.Context(), orch.DB())
		for _, u := range users {
			avatar := resolveAvatarURL(u.ID, u.AvatarUrl.String, versions)
			resp = append(resp, UserResp{
				ID:               u.ID,
				Name:             u.Name,
				Email:            u.Email,
				Role:             u.Role,
				AvatarURL:        avatar,
				TwoFactorEnabled: isUser2FAEnabled(r.Context(), orch, u.ID),
				CreatedAt:        u.CreatedAt.Format(time.RFC3339),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func handleCreateUser(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateUserPayload
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Email == "" || req.Name == "" || req.Password == "" {
			RespondError(w, http.StatusBadRequest, "name, email and password are required")
			return
		}
		if req.Role == "" {
			req.Role = "member"
		}
		if !knownRole(req.Role) {
			RespondError(w, http.StatusBadRequest, unknownRoleMessage)
			return
		}
		if store.IsPublicPassword(req.Password) {
			RespondError(w, http.StatusBadRequest, store.ErrPublicPassword.Error())
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), store.PasswordCost)
		if err != nil {
			http.Error(w, `{"error":"Failed to hash password"}`, http.StatusInternalServerError)
			return
		}

		id := fmt.Sprintf("usr-%d", time.Now().UnixMilli())
		user, err := orch.Queries().CreateUser(r.Context(), db.CreateUserParams{
			ID:           id,
			Name:         req.Name,
			Email:        req.Email,
			PasswordHash: string(hash),
			Role:         req.Role,
			AvatarUrl:    sql.NullString{String: "", Valid: false},
		})
		if err != nil {
			if isSQLiteUniqueErr(err) {
				RespondError(w, http.StatusConflict, "user with this email already exists")
				return
			}
			RespondError(w, http.StatusBadRequest, "failed to create user")
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "create_user",
			TargetType: "user",
			TargetID:   user.ID,
			TargetName: user.Name,
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":        user.ID,
			"name":      user.Name,
			"email":     user.Email,
			"role":      user.Role,
			"createdAt": user.CreatedAt.Format(time.RFC3339),
		})
	}
}

func handleUpdateUserRole(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := chi.URLParam(r, "id")
		var req UpdateRolePayload
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"Invalid request payload"}`, http.StatusBadRequest)
			return
		}
		if req.Role == "" {
			http.Error(w, `{"error":"Role is required"}`, http.StatusBadRequest)
			return
		}
		if !knownRole(req.Role) {
			RespondError(w, http.StatusBadRequest, unknownRoleMessage)
			return
		}

		query := `UPDATE users SET role = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND (? = 'admin' OR ` + anotherAdmin + `) RETURNING id, name, email, role, avatar_url, created_at, updated_at`
		row := orch.DB().QueryRowContext(r.Context(), query, req.Role, userID, req.Role, userID)
		var id, name, email, role string
		var avatar sql.NullString
		var createdAt, updatedAt time.Time
		if err := row.Scan(&id, &name, &email, &role, &avatar, &createdAt, &updatedAt); err != nil {
			if err == sql.ErrNoRows {
				respondUserNotChanged(w, r, orch, userID)
			} else {
				http.Error(w, fmt.Sprintf(`{"error":"Failed to update role: %s"}`, err.Error()), http.StatusInternalServerError)
			}
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_user_role",
			TargetType: "user",
			TargetID:   id,
			TargetName: name,
		})

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":        id,
			"name":      name,
			"email":     email,
			"role":      role,
			"createdAt": createdAt.Format(time.RFC3339),
		})
	}
}

func handleDeleteUser(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := chi.URLParam(r, "id")
		res, err := orch.DB().ExecContext(r.Context(), `DELETE FROM users WHERE id = ? AND `+anotherAdmin, userID, userID)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"Failed to delete user: %s"}`, err.Error()), http.StatusInternalServerError)
			return
		}
		if rows, _ := res.RowsAffected(); rows == 0 {
			respondUserNotChanged(w, r, orch, userID)
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "delete_user",
			TargetType: "user",
			TargetID:   userID,
			TargetName: userID,
		})

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
	}
}

func handleSendInvite(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ConsoleURL string `json:"consoleUrl"`
		}
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		id := chi.URLParam(r, "id")
		user, _ := GetUserFromContext(r.Context())
		email, err := orch.SendInvite(r.Context(), id, req.ConsoleURL, user)
		if err != nil {
			code := http.StatusBadGateway
			if _, ok := errors.AsType[orchestrator.ErrInvite](err); ok {
				code = http.StatusBadRequest
			}
			RespondError(w, code, err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "send_invite",
			TargetType: "user",
			TargetID:   id,
			TargetName: email,
		})
		RespondNoContent(w)
	}
}

type AcceptInvitePayload struct {
	Token    string `json:"token"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func handleAcceptInvite(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req AcceptInvitePayload
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"Invalid request payload"}`, http.StatusBadRequest)
			return
		}

		req.Token = strings.TrimSpace(req.Token)
		req.Email = strings.TrimSpace(req.Email)
		req.Name = strings.TrimSpace(req.Name)
		if req.Token == "" {
			http.Error(w, `{"error":"Invitation token is required"}`, http.StatusBadRequest)
			return
		}
		if req.Email == "" || req.Name == "" || len(req.Password) < 8 {
			http.Error(w, `{"error":"Email, name, and password (min 8 chars) are required"}`, http.StatusBadRequest)
			return
		}

		// Strictly verify invitation token from user_invites setting
		s, err := orch.Queries().GetSetting(r.Context(), "user_invites")
		if err != nil || s.Value == "" {
			http.Error(w, `{"error":"Invalid or already redeemed invitation token"}`, http.StatusBadRequest)
			return
		}

		var invites []map[string]any
		if err := json.Unmarshal([]byte(s.Value), &invites); err != nil || len(invites) == 0 {
			http.Error(w, `{"error":"Invalid or already redeemed invitation token"}`, http.StatusBadRequest)
			return
		}

		var matched map[string]any
		var remaining []map[string]any
		for _, inv := range invites {
			code, _ := inv["inviteCode"].(string)
			tok, _ := inv["token"].(string)
			if (code != "" && code == req.Token) || (tok != "" && tok == req.Token) {
				matched = inv
			} else {
				remaining = append(remaining, inv)
			}
		}

		if matched == nil {
			http.Error(w, `{"error":"Invalid or already redeemed invitation token"}`, http.StatusBadRequest)
			return
		}

		if expStr, ok := matched["expiresAt"].(string); ok && expStr != "" {
			if expTime, err := time.Parse(time.RFC3339, expStr); err == nil && time.Now().After(expTime) {
				http.Error(w, `{"error":"This invitation has expired"}`, http.StatusBadRequest)
				return
			}
		}

		if invEmail, ok := matched["email"].(string); ok && invEmail != "" {
			if !strings.EqualFold(invEmail, req.Email) {
				http.Error(w, `{"error":"Email does not match invitation recipient"}`, http.StatusBadRequest)
				return
			}
		}

		// An invite makes an account. It must not reset the password of one, or go around its 2FA.
		var taken int
		if err := orch.DB().QueryRowContext(r.Context(), `SELECT COUNT(*) FROM users WHERE LOWER(email) = LOWER(?)`, req.Email).Scan(&taken); err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to look up the account")
			return
		}
		if taken > 0 {
			RespondError(w, http.StatusConflict, "this email already has an account: sign in with it instead")
			return
		}

		if store.IsPublicPassword(req.Password) {
			RespondError(w, http.StatusBadRequest, store.ErrPublicPassword.Error())
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), store.PasswordCost)
		if err != nil {
			http.Error(w, `{"error":"Failed to hash password"}`, http.StatusInternalServerError)
			return
		}

		// Only one request can still find the list as it was read.
		newJSON, _ := json.Marshal(remaining)
		res, err := orch.DB().ExecContext(r.Context(), `UPDATE cluster_settings SET value = ?, updated_at = CURRENT_TIMESTAMP WHERE key = 'user_invites' AND value = ?`, string(newJSON), s.Value)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to redeem the invitation")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			RespondError(w, http.StatusConflict, "the invitations just changed: try again")
			return
		}

		user, err := orch.Queries().CreateUser(r.Context(), db.CreateUserParams{
			ID:           fmt.Sprintf("usr-%d", time.Now().UnixMilli()),
			Name:         req.Name,
			Email:        req.Email,
			PasswordHash: string(hash),
			Role:         "member", // an invite never makes an administrator
			AvatarUrl:    sql.NullString{String: "", Valid: false},
		})
		if err != nil {
			RespondError(w, http.StatusBadRequest, "failed to create user")
			return
		}

		token := "tako_tk_" + randomHexID(24)
		orch.RegisterUserSession(token, user, sessionMeta(r))
		setSessionCookie(w, r, token)

		avatar := userAvatarURL(r.Context(), orch, user.ID, user.AvatarUrl.String)

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			ActorID:    user.ID,
			ActorName:  user.Name,
			ActorEmail: user.Email,
			Action:     "accept_invite",
			TargetType: "user",
			TargetID:   user.ID,
			TargetName: user.Name,
		})

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(LoginResponse{
			Token: token,
			User: AuthUserResponse{
				ID:               user.ID,
				Name:             user.Name,
				Email:            user.Email,
				Role:             user.Role,
				AvatarURL:        avatar,
				TwoFactorEnabled: false,
				CreatedAt:        user.CreatedAt.Format(time.RFC3339),
				Handle:           user.Handle,
				Timezone:         user.Timezone,
			},
		})
	}
}
