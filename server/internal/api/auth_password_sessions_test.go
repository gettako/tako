package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
)

func TestChangePassword_RevokesOtherSessionsKeepsCurrent(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	router := newTestRouter(t, dbConn, orch)

	user, err := orch.Queries().GetUserByEmail(context.Background(), "admin@gettako.dev")
	if err != nil {
		t.Fatal(err)
	}
	orch.RegisterUserSession("current-token", user)
	orch.RegisterUserSession("stolen-token", user)

	body, _ := json.Marshal(ChangePasswordRequest{CurrentPassword: "secret12345", NewPassword: "brand-new-pass"})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/auth/password", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer current-token")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if _, ok := orch.GetUserSession("stolen-token"); ok {
		t.Error("a session opened before the password change must be revoked")
	}
	if _, ok := orch.GetUserSession("current-token"); !ok {
		t.Error("the session that changed the password must stay signed in")
	}
}
