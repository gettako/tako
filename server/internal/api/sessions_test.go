package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
)

func TestSessionsScopedPerUser(t *testing.T) {
	ctx := context.Background()
	database, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	if err := store.Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	router := newTestRouter(t, database, orch)

	// Admin user (seeded) with two active tokens
	adminUser, err := orch.Queries().GetUserByID(ctx, "usr_admin")
	if err != nil {
		t.Fatalf("get admin user: %v", err)
	}
	adminTok1 := "tako_tk_admin_sess_1"
	adminTok2 := "tako_tk_admin_sess_2"
	orch.RegisterUserSession(adminTok1, adminUser)
	orch.RegisterUserSession(adminTok2, adminUser)

	// Non-admin user (member) with one active token
	memberUser, err := orch.Queries().CreateUser(ctx, db.CreateUserParams{
		ID:           "usr_member_sess",
		Email:        "member-sess@gettako.dev",
		PasswordHash: "unused",
		Name:         "Member User",
		Role:         "member",
	})
	if err != nil {
		t.Fatalf("create member user: %v", err)
	}
	memberTok := "tako_tk_member_sess_1"
	orch.RegisterUserSession(memberTok, memberUser)

	// Seed legacy global user_sessions setting containing both users' sessions
	legacy := []SessionItem{
		{ID: "sess-admin-1", UserID: adminUser.ID, IPAddress: "10.0.0.1", Current: true, LastActive: "Just now"},
		{ID: "sess-admin-2", UserID: adminUser.ID, IPAddress: "10.0.0.2", Current: false, LastActive: "5m ago"},
		{ID: "sess-member-1", UserID: memberUser.ID, IPAddress: "10.0.0.3", Current: true, LastActive: "Just now"},
		{ID: "sess-member-2", UserID: memberUser.ID, IPAddress: "10.0.0.4", Current: false, LastActive: "10m ago"},
	}
	raw, _ := json.Marshal(legacy)
	if _, err := orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "user_sessions",
		Value: string(raw),
	}); err != nil {
		t.Fatalf("seed legacy sessions: %v", err)
	}

	doReq := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	getSessions := func(token string) []SessionItem {
		w := doReq(http.MethodGet, "/api/v1/auth/sessions", token)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /auth/sessions: got %d (%s)", w.Code, w.Body.String())
		}
		var items []SessionItem
		if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil {
			t.Fatalf("decode sessions: %v", err)
		}
		return items
	}

	// 1. Each user only sees their own sessions
	adminSessions := getSessions(adminTok1)
	if len(adminSessions) != 2 {
		t.Fatalf("admin should see 2 sessions, got %d: %+v", len(adminSessions), adminSessions)
	}
	for _, s := range adminSessions {
		if s.UserID != adminUser.ID {
			t.Fatalf("admin saw another user's session: %+v", s)
		}
	}

	memberSessions := getSessions(memberTok)
	if len(memberSessions) != 2 {
		t.Fatalf("member should see 2 sessions, got %d: %+v", len(memberSessions), memberSessions)
	}
	for _, s := range memberSessions {
		if s.UserID != memberUser.ID {
			t.Fatalf("member saw another user's session: %+v", s)
		}
	}

	// 2. Non-admin cannot delete admin's session -> 404
	if w := doReq(http.MethodDelete, "/api/v1/auth/sessions/sess-admin-2", memberTok); w.Code != http.StatusNotFound {
		t.Fatalf("member deleting admin session: got %d want 404 (%s)", w.Code, w.Body.String())
	}

	// 3. Admin cannot delete non-admin's session via self-scoped endpoint -> 404
	if w := doReq(http.MethodDelete, "/api/v1/auth/sessions/sess-member-2", adminTok1); w.Code != http.StatusNotFound {
		t.Fatalf("admin deleting member session: got %d want 404 (%s)", w.Code, w.Body.String())
	}

	// 4. Deleting non-existent session -> 404
	if w := doReq(http.MethodDelete, "/api/v1/auth/sessions/does-not-exist", adminTok1); w.Code != http.StatusNotFound {
		t.Fatalf("deleting unknown session: got %d want 404", w.Code)
	}

	// 5. Member can delete own non-current session -> 200
	if w := doReq(http.MethodDelete, "/api/v1/auth/sessions/sess-member-2", memberTok); w.Code != http.StatusOK {
		t.Fatalf("member deleting own session: got %d want 200 (%s)", w.Code, w.Body.String())
	}
	if got := getSessions(memberTok); len(got) != 1 || got[0].ID != "sess-member-1" {
		t.Fatalf("expected only sess-member-1 left, got %+v", got)
	}
	// Admin still has both sessions intact
	if got := getSessions(adminTok1); len(got) != 2 {
		t.Fatalf("admin sessions should be untouched, got %+v", got)
	}

	// 6. Admin revoke-others only touches admin's other sessions and tokens, not member's
	if w := doReq(http.MethodPost, "/api/v1/auth/sessions/revoke-others", adminTok1); w.Code != http.StatusOK {
		t.Fatalf("admin revoke-others: got %d want 200 (%s)", w.Code, w.Body.String())
	}
	if got := getSessions(adminTok1); len(got) != 1 || got[0].ID != "sess-admin-1" {
		t.Fatalf("expected only admin current session left, got %+v", got)
	}
	// Admin's current token still works; admin's second token is revoked
	if w := doReq(http.MethodGet, "/api/v1/auth/me", adminTok1); w.Code != http.StatusOK {
		t.Fatalf("admin current token must remain valid, got %d", w.Code)
	}
	if w := doReq(http.MethodGet, "/api/v1/auth/me", adminTok2); w.Code != http.StatusUnauthorized {
		t.Fatalf("admin other token must be revoked, got %d", w.Code)
	}
	// Member's token and session are completely untouched
	if w := doReq(http.MethodGet, "/api/v1/auth/me", memberTok); w.Code != http.StatusOK {
		t.Fatalf("member token must remain valid, got %d", w.Code)
	}
	if got := getSessions(memberTok); len(got) != 1 || got[0].ID != "sess-member-1" {
		t.Fatalf("member session must remain intact, got %+v", got)
	}
}
