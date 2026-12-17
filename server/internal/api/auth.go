package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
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

type PasskeyItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CredentialID string `json:"credentialId,omitempty"`
	CreatedAt    string `json:"createdAt"`
	LastUsedAt   string `json:"lastUsedAt,omitempty"`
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
		MaxAge:   24 * 60 * 60,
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
	if q := r.URL.Query().Get("token"); q != "" {
		return strings.TrimSpace(q)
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
			r.Post("/passkeys", handleAddPasskey(orch))
			r.Delete("/passkeys/{id}", handleDeletePasskey(orch))
			r.Get("/sessions", handleGetSessions(orch))
			r.Delete("/sessions/{id}", handleDeleteSession(orch))
			r.Post("/sessions/revoke-others", handleRevokeOtherSessions(orch))
			r.Get("/users", handleListUsers(orch))
			r.With(RequireAdmin).Post("/users", handleCreateUser(orch))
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

		twoFAState, twoFactorEnabled := loadUser2FA(r.Context(), orch, user.ID)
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
			if decErr != nil || !security.VerifyTOTPCode(secret, totpCode, time.Now()) {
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
		orch.RegisterUserSession(token, user)
		setSessionCookie(w, r, token)

		avatar := ""
		if user.AvatarUrl.Valid {
			avatar = user.AvatarUrl.String
		}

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

func loadUser2FA(ctx context.Context, orch *orchestrator.Orchestrator, userID string) (storedUser2FA, bool) {
	if userID == "" {
		return storedUser2FA{}, false
	}
	if s, err := orch.Queries().GetSetting(ctx, user2FAKey(userID)); err == nil && s.Value != "" {
		var st storedUser2FA
		if err := json.Unmarshal([]byte(s.Value), &st); err == nil {
			return st, st.Enabled && st.SecretEnc != ""
		}
	}
	return storedUser2FA{}, false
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

func isUser2FAEnabled(ctx context.Context, orch *orchestrator.Orchestrator, userID string) bool {
	_, enabled := loadUser2FA(ctx, orch, userID)
	return enabled
}

func handleGetMe(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			http.Error(w, `{"error":"No authenticated user"}`, http.StatusUnauthorized)
			return
		}

		avatar := ""
		if user.AvatarUrl.Valid {
			avatar = user.AvatarUrl.String
		}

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
		updated, err := orch.Queries().UpdateUserProfile(r.Context(), db.UpdateUserProfileParams{
			ID:    targetUser.ID,
			Name:  req.Name,
			Email: req.Email,
			AvatarUrl: sql.NullString{
				String: req.AvatarURL,
				Valid:  req.AvatarURL != "",
			},
		})
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"Failed to update profile: %s"}`, err.Error()), http.StatusInternalServerError)
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_profile",
			TargetType: "user",
			TargetID:   updated.ID,
			TargetName: updated.Name,
		})

		twoFactorEnabled := isUser2FAEnabled(r.Context(), orch, updated.ID)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(AuthUserResponse{
			ID:               updated.ID,
			Name:             updated.Name,
			Email:            updated.Email,
			Role:             updated.Role,
			AvatarURL:        req.AvatarURL,
			TwoFactorEnabled: twoFactorEnabled,
			CreatedAt:        updated.CreatedAt.Format(time.RFC3339),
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

		newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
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

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "change_password",
			TargetType: "user",
			TargetID:   dbUser.ID,
			TargetName: dbUser.Name,
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
	}
}

func handleSetup2FA(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			RespondError(w, http.StatusUnauthorized, "unauthenticated")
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

		st, _ := loadUser2FA(r.Context(), orch, user.ID)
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

		st, activeEnabled := loadUser2FA(r.Context(), orch, user.ID)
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
			if decErr != nil || !security.VerifyTOTPCode(pendingSecret, code, time.Now()) {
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
			if activeSecret, decErr := security.Decrypt(st.SecretEnc); decErr == nil && security.VerifyTOTPCode(activeSecret, code, time.Now()) {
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

func handleGetPasskeys(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		passkeys := []PasskeyItem{}
		if s, err := orch.Queries().GetSetting(r.Context(), "user_passkeys"); err == nil {
			_ = json.Unmarshal([]byte(s.Value), &passkeys)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(passkeys)
	}
}

func handleAddPasskey(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID           string `json:"id,omitempty"`
			Name         string `json:"name"`
			CredentialID string `json:"credentialId,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
			http.Error(w, `{"error":"Passkey name is required"}`, http.StatusBadRequest)
			return
		}

		passkeys := []PasskeyItem{}
		if s, err := orch.Queries().GetSetting(r.Context(), "user_passkeys"); err == nil {
			_ = json.Unmarshal([]byte(s.Value), &passkeys)
		}

		credID := strings.TrimSpace(req.CredentialID)
		if credID == "" {
			credID = strings.TrimSpace(req.ID)
		}

		id := strings.TrimSpace(req.ID)
		if id == "" {
			if credID != "" {
				id = credID
			} else {
				id = fmt.Sprintf("pk-%d", time.Now().UnixMilli())
			}
		}

		newItem := PasskeyItem{
			ID:           id,
			Name:         strings.TrimSpace(req.Name),
			CredentialID: credID,
			CreatedAt:    time.Now().UTC().Format(time.RFC3339),
			LastUsedAt:   "Just now",
		}
		passkeys = append(passkeys, newItem)

		data, _ := json.Marshal(passkeys)
		_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
			Key:   "user_passkeys",
			Value: string(data),
		})

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "add_passkey",
			TargetType: "user_security",
			TargetID:   newItem.ID,
			TargetName: newItem.Name,
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(newItem)
	}
}

type PasskeyLoginRequest struct {
	CredentialID string `json:"credentialId"`
}

func handlePasskeyLogin(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req PasskeyLoginRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid request payload"})
			return
		}

		req.CredentialID = strings.TrimSpace(req.CredentialID)
		if req.CredentialID == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Credential ID is required"})
			return
		}

		clientIP := extractRequestIP(r)
		rateLimitKey := clientIP + ":passkey:" + req.CredentialID
		if globalLoginTracker.isBlocked(rateLimitKey) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Too many failed login attempts. Please try again later."})
			return
		}

		passkeys := []PasskeyItem{}
		if s, err := orch.Queries().GetSetting(r.Context(), "user_passkeys"); err == nil {
			_ = json.Unmarshal([]byte(s.Value), &passkeys)
		}

		if len(passkeys) == 0 {
			globalLoginTracker.recordFailure(rateLimitKey)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "No registered passkey found on this server. Please sign in with password and add a passkey in Profile."})
			return
		}

		matchedIndex := -1
		for i, pk := range passkeys {
			if pk.ID == req.CredentialID || (pk.CredentialID != "" && pk.CredentialID == req.CredentialID) {
				matchedIndex = i
				break
			}
		}

		if matchedIndex == -1 {
			globalLoginTracker.recordFailure(rateLimitKey)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid passkey or passkey not registered"})
			return
		}

		// Update LastUsedAt for the matched passkey
		passkeys[matchedIndex].LastUsedAt = "Just now"
		if data, err := json.Marshal(passkeys); err == nil {
			_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
				Key:   "user_passkeys",
				Value: string(data),
			})
		}

		users, err := orch.Queries().ListUsers(r.Context())
		if err != nil || len(users) == 0 {
			globalLoginTracker.recordFailure(rateLimitKey)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "User not found"})
			return
		}

		globalLoginTracker.reset(rateLimitKey)

		targetUser := users[0]
		avatar := ""
		if targetUser.AvatarUrl.Valid {
			avatar = targetUser.AvatarUrl.String
		}

		twoFactorEnabled := isUser2FAEnabled(r.Context(), orch, targetUser.ID)
		token := "tako_tk_" + randomHexID(24)
		if fullUser, err := orch.Queries().GetUserByID(r.Context(), targetUser.ID); err == nil {
			orch.RegisterUserSession(token, fullUser)
		}
		setSessionCookie(w, r, token)

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "login_passkey",
			TargetType: "user",
			TargetID:   targetUser.ID,
			TargetName: targetUser.Name,
		})

		resp := LoginResponse{
			Token: token,
			User: AuthUserResponse{
				ID:               targetUser.ID,
				Name:             targetUser.Name,
				Email:            targetUser.Email,
				Role:             targetUser.Role,
				AvatarURL:        avatar,
				TwoFactorEnabled: twoFactorEnabled,
				CreatedAt:        targetUser.CreatedAt.Format(time.RFC3339),
			},
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func handleDeletePasskey(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if id == "" {
			http.Error(w, `{"error":"ID is required"}`, http.StatusBadRequest)
			return
		}

		passkeys := []PasskeyItem{}
		if s, err := orch.Queries().GetSetting(r.Context(), "user_passkeys"); err == nil {
			_ = json.Unmarshal([]byte(s.Value), &passkeys)
		}

		filtered := make([]PasskeyItem, 0, len(passkeys))
		for _, pk := range passkeys {
			if pk.ID != id {
				filtered = append(filtered, pk)
			}
		}

		data, _ := json.Marshal(filtered)
		_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
			Key:   "user_passkeys",
			Value: string(data),
		})

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "remove_passkey",
			TargetType: "user_security",
			TargetID:   id,
			TargetName: id,
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
	}
}

func userSessionsKey(userID string) string {
	return "user_sessions:" + userID
}

func loadUserSessions(ctx context.Context, orch *orchestrator.Orchestrator, userID string) []SessionItem {
	key := userSessionsKey(userID)
	if s, err := orch.Queries().GetSetting(ctx, key); err == nil {
		var raw []SessionItem
		_ = json.Unmarshal([]byte(s.Value), &raw)
		scoped := make([]SessionItem, 0, len(raw))
		for _, item := range raw {
			if item.UserID == "" || item.UserID == userID {
				item.UserID = userID
				scoped = append(scoped, item)
			}
		}
		return scoped
	}

	// Lazy, safe migration from legacy global "user_sessions" key: only copy entries owned by userID.
	if legacy, err := orch.Queries().GetSetting(ctx, "user_sessions"); err == nil {
		var all []SessionItem
		_ = json.Unmarshal([]byte(legacy.Value), &all)
		migrated := make([]SessionItem, 0)
		for _, item := range all {
			if item.UserID == userID || (item.UserID == "" && userID == "usr_admin") {
				item.UserID = userID
				migrated = append(migrated, item)
			}
		}
		if len(migrated) > 0 {
			saveUserSessions(ctx, orch, userID, migrated)
		}
		return migrated
	}
	return []SessionItem{}
}

func saveUserSessions(ctx context.Context, orch *orchestrator.Orchestrator, userID string, sessions []SessionItem) {
	data, _ := json.Marshal(sessions)
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   userSessionsKey(userID),
		Value: string(data),
	})
}

func handleGetSessions(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := resolveAuthUser(r, orch)
		if err != nil {
			http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}

		sessions := loadUserSessions(r.Context(), orch, user.ID)

		// Ensure there is at least the current session representing the user's connection
		if len(sessions) == 0 {
			ip := extractRequestIP(r)
			ua := r.UserAgent()
			device := "Browser Session"
			if strings.Contains(ua, "Macintosh") {
				device = "MacBook (macOS)"
			} else if strings.Contains(ua, "Windows") {
				device = "PC (Windows)"
			} else if strings.Contains(ua, "iPhone") {
				device = "iPhone (iOS)"
			} else if strings.Contains(ua, "Linux") {
				device = "Linux Workstation"
			}

			sessions = append(sessions, SessionItem{
				ID:         "sess-active",
				UserID:     user.ID,
				IPAddress:  ip,
				UserAgent:  ua,
				Device:     device,
				Location:   "Active Connection",
				Current:    true,
				LastActive: "Just now",
			})

			saveUserSessions(r.Context(), orch, user.ID, sessions)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(sessions)
	}
}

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

		sessions := loadUserSessions(r.Context(), orch, user.ID)

		filtered := make([]SessionItem, 0, len(sessions))
		found := false
		for _, s := range sessions {
			if s.ID == id && s.UserID == user.ID {
				found = true
				continue
			}
			filtered = append(filtered, s)
		}

		if !found {
			http.Error(w, `{"error":"Session not found"}`, http.StatusNotFound)
			return
		}

		saveUserSessions(r.Context(), orch, user.ID, filtered)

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

		sessions := loadUserSessions(r.Context(), orch, user.ID)

		filtered := make([]SessionItem, 0, 1)
		for _, s := range sessions {
			if s.Current {
				filtered = append(filtered, s)
				break
			}
		}
		if len(filtered) == 0 && len(sessions) > 0 {
			filtered = append(filtered, sessions[0])
		}

		saveUserSessions(r.Context(), orch, user.ID, filtered)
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
		for _, u := range users {
			var avatar string
			if u.AvatarUrl.Valid && u.AvatarUrl.String != "" {
				avatar = u.AvatarUrl.String
			} else {
				cleanSeed := strings.ToLower(strings.TrimSpace(u.Email))
				avatar = fmt.Sprintf("https://api.dicebear.com/10.x/big-smile/png?seed=%s", md5Hex(cleanSeed))
			}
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
		if req.Email == "" || req.Name == "" {
			http.Error(w, `{"error":"Name and email are required"}`, http.StatusBadRequest)
			return
		}
		if req.Role == "" {
			req.Role = "member"
		}
		pwd := req.Password
		if pwd == "" {
			pwd = "password123"
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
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

		query := `UPDATE users SET role = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? RETURNING id, name, email, role, avatar_url, created_at, updated_at`
		row := orch.DB().QueryRowContext(r.Context(), query, req.Role, userID)
		var id, name, email, role string
		var avatar sql.NullString
		var createdAt, updatedAt time.Time
		if err := row.Scan(&id, &name, &email, &role, &avatar, &createdAt, &updatedAt); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"User not found"}`, http.StatusNotFound)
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
		res, err := orch.DB().ExecContext(r.Context(), `DELETE FROM users WHERE id = ?`, userID)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"Failed to delete user: %s"}`, err.Error()), http.StatusInternalServerError)
			return
		}
		rows, _ := res.RowsAffected()
		if rows > 0 {
			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "delete_user",
				TargetType: "user",
				TargetID:   userID,
				TargetName: userID,
			})
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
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

		// Prevent taking over existing administrator accounts under any circumstances
		if existingUser, err := orch.Queries().GetUserByEmail(r.Context(), req.Email); err == nil {
			if existingUser.Role == "admin" {
				http.Error(w, `{"error":"Forbidden: cannot overwrite existing administrator account"}`, http.StatusForbidden)
				return
			}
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

		assignedRole := "member"
		if invRole, ok := matched["role"].(string); ok && invRole != "" && invRole != "admin" {
			assignedRole = invRole
		}

		// Consume invite
		newJSON, _ := json.Marshal(remaining)
		_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
			Key:   "user_invites",
			Value: string(newJSON),
		})

		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			http.Error(w, `{"error":"Failed to hash password"}`, http.StatusInternalServerError)
			return
		}

		user, err := orch.Queries().GetUserByEmail(r.Context(), req.Email)
		if err == nil {
			updatedUser, err := orch.Queries().UpdateUserPassword(r.Context(), db.UpdateUserPasswordParams{
				ID:           user.ID,
				PasswordHash: string(hash),
			})
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":"Failed to update password: %s"}`, err.Error()), http.StatusInternalServerError)
				return
			}
			user = updatedUser
			if req.Name != "" && req.Name != user.Name {
				_ = orch.DB().QueryRowContext(r.Context(), `UPDATE users SET name = ? WHERE id = ? RETURNING id`, req.Name, user.ID).Scan(&user.ID)
				user.Name = req.Name
			}
		} else {
			id := fmt.Sprintf("usr-%d", time.Now().UnixMilli())
			newUser, err := orch.Queries().CreateUser(r.Context(), db.CreateUserParams{
				ID:           id,
				Name:         req.Name,
				Email:        req.Email,
				PasswordHash: string(hash),
				Role:         assignedRole,
				AvatarUrl:    sql.NullString{String: "", Valid: false},
			})
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":"Failed to create user: %s"}`, err.Error()), http.StatusBadRequest)
				return
			}
			user = newUser
		}

		token := "tako_tk_" + randomHexID(24)
		orch.RegisterUserSession(token, user)
		setSessionCookie(w, r, token)

		avatar := ""
		if user.AvatarUrl.Valid {
			avatar = user.AvatarUrl.String
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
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
			},
		})
	}
}
