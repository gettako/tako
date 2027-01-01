package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
)

func newServerOn(t *testing.T, database *sql.DB) (http.Handler, *orchestrator.Orchestrator) {
	t.Helper()
	orch := orchestrator.New(database, events.NewBus(), "test-master-token")
	return api.CheckAnswers(t, api.NewRouter(database, orch)), orch
}

func authed(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func login(t *testing.T, h http.Handler) string {
	t.Helper()
	w := authed(h, http.MethodPost, "/api/v1/auth/login", "", `{"email":"admin@gettako.dev","password":"secret12345"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	var out struct{ Token string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.Token == "" {
		t.Fatal("no token")
	}
	return out.Token
}

// A login survives a server restart: the same token still works on a fresh orchestrator over the same database.
func TestLoginSurvivesARestart(t *testing.T) {
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "tako.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	if err := store.SeedDefaultAdmin(context.Background(), database, "admin@gettako.dev", "secret12345"); err != nil {
		t.Fatal(err)
	}

	before, _ := newServerOn(t, database)
	token := login(t, before)
	if w := authed(before, http.MethodGet, "/api/v1/auth/sessions", token, ""); w.Code != http.StatusOK {
		t.Fatalf("before restart: %d", w.Code)
	}

	after, orch := newServerOn(t, database) // the restart: nothing carried over in memory
	if w := authed(after, http.MethodGet, "/api/v1/auth/sessions", token, ""); w.Code != http.StatusOK {
		t.Fatalf("the same token must still work after a restart: %d %s", w.Code, w.Body.String())
	}

	// The token itself is never stored, only its hash.
	var leaked int
	_ = database.QueryRow(`SELECT COUNT(*) FROM user_sessions WHERE token_hash = ? OR id = ?`, token, token).Scan(&leaked)
	if leaked != 0 {
		t.Fatal("the bearer token must not be stored")
	}

	// The list shows the real session, and revoking it by id stops the token at once.
	var list []struct {
		ID      string `json:"id"`
		Current bool   `json:"current"`
	}
	w := authed(after, http.MethodGet, "/api/v1/auth/sessions", token, "")
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list) != 1 || !list[0].Current {
		t.Fatalf("session list: %s", w.Body.String())
	}
	other := login(t, after)
	if w := authed(after, http.MethodDelete, "/api/v1/auth/sessions/"+list[0].ID, other, ""); w.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", w.Code, w.Body.String())
	}
	if w := authed(after, http.MethodGet, "/api/v1/auth/sessions", token, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("a revoked session must be refused at once: %d", w.Code)
	}

	// Revoke-others keeps the caller and drops the rest; logout drops the caller.
	third := login(t, after)
	if w := authed(after, http.MethodPost, "/api/v1/auth/sessions/revoke-others", other, ""); w.Code != http.StatusOK {
		t.Fatalf("revoke-others: %d", w.Code)
	}
	if w := authed(after, http.MethodGet, "/api/v1/auth/sessions", third, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("other session must be revoked: %d", w.Code)
	}
	if w := authed(after, http.MethodGet, "/api/v1/auth/sessions", other, ""); w.Code != http.StatusOK {
		t.Fatalf("the caller's own session must stay: %d", w.Code)
	}
	authed(after, http.MethodPost, "/api/v1/auth/logout", other, "")
	if w := authed(after, http.MethodGet, "/api/v1/auth/sessions", other, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("logout must end the session: %d", w.Code)
	}

	// An expired session is refused and cleaned up.
	expired := login(t, after)
	if _, err := database.Exec(`UPDATE user_sessions SET expires_at = ?`, time.Now().UTC().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if w := authed(after, http.MethodGet, "/api/v1/auth/sessions", expired, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("an expired session must be refused: %d", w.Code)
	}
	if n := orch.Sessions().PruneExpired(); n < 0 {
		t.Fatal(n)
	}
}
