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
	"gettako.dev/tako/internal/store/storetest"
)

func TestSessionsScopedPerUser(t *testing.T) {
	ctx := context.Background()
	database, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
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

	// 1. Each user only sees their own sessions, and the list is the real session store.
	adminSessions := getSessions(adminTok1)
	var adminCurrent, adminOther string
	for _, s := range adminSessions {
		if s.UserID != adminUser.ID {
			t.Fatalf("admin saw another user's session: %+v", s)
		}
		if s.Current {
			adminCurrent = s.ID
		} else if adminOther == "" {
			adminOther = s.ID
		}
	}
	if adminCurrent == "" || adminOther == "" {
		t.Fatalf("admin should see its current and another session: %+v", adminSessions)
	}
	memberSessions := getSessions(memberTok)
	if len(memberSessions) != 1 || memberSessions[0].UserID != memberUser.ID || !memberSessions[0].Current {
		t.Fatalf("member should see only its own session, got %+v", memberSessions)
	}

	// 2. Nobody can revoke another user's session, by id: 404.
	if w := doReq(http.MethodDelete, "/api/v1/auth/sessions/"+adminOther, memberTok); w.Code != http.StatusNotFound {
		t.Fatalf("member deleting admin session: got %d want 404 (%s)", w.Code, w.Body.String())
	}
	if w := doReq(http.MethodDelete, "/api/v1/auth/sessions/"+memberSessions[0].ID, adminTok1); w.Code != http.StatusNotFound {
		t.Fatalf("admin deleting member session: got %d want 404 (%s)", w.Code, w.Body.String())
	}
	if w := doReq(http.MethodDelete, "/api/v1/auth/sessions/does-not-exist", adminTok1); w.Code != http.StatusNotFound {
		t.Fatalf("deleting unknown session: got %d want 404", w.Code)
	}
	if got := getSessions(memberTok); len(got) != 1 {
		t.Fatalf("member session must be untouched, got %+v", got)
	}

	// 3. Admin revoke-others only touches admin's other sessions, not the member's.
	if w := doReq(http.MethodPost, "/api/v1/auth/sessions/revoke-others", adminTok1); w.Code != http.StatusOK {
		t.Fatalf("admin revoke-others: got %d want 200 (%s)", w.Code, w.Body.String())
	}
	if got := getSessions(adminTok1); len(got) != 1 || got[0].ID != adminCurrent {
		t.Fatalf("expected only admin current session left, got %+v", got)
	}
	if w := doReq(http.MethodGet, "/api/v1/auth/me", adminTok2); w.Code != http.StatusUnauthorized {
		t.Fatalf("admin other token must be revoked, got %d", w.Code)
	}
	if w := doReq(http.MethodGet, "/api/v1/auth/me", memberTok); w.Code != http.StatusOK {
		t.Fatalf("member token must remain valid, got %d", w.Code)
	}
}
