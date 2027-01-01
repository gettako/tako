package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
)

func getSystemDatabase(t *testing.T, path string) api.SystemDatabaseResponse {
	t.Helper()
	database, err := store.OpenDB(path)
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if err := store.SeedDefaultAdmin(context.Background(), database, "admin@gettako.dev", "secret12345"); err != nil {
		t.Fatalf("SeedDefaultAdmin failed: %v", err)
	}

	orch := orchestrator.New(database, events.NewBus(), "test-master-token")
	user, err := orch.Queries().GetUserByEmail(context.Background(), "admin@gettako.dev")
	if err != nil {
		t.Fatalf("GetUserByEmail failed: %v", err)
	}
	orch.RegisterUserSession("db-size-token", user)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/database", nil)
	req.Header.Set("Authorization", "Bearer db-size-token")
	w := httptest.NewRecorder()
	api.CheckAnswers(t, api.NewRouter(database, orch)).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp api.SystemDatabaseResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp
}

func TestSystemDatabaseReportsFileSize(t *testing.T) {
	resp := getSystemDatabase(t, filepath.Join(t.TempDir(), "tako.db"))
	if !resp.Available {
		t.Fatalf("a file database must report its size")
	}
	// Migrations and the seeded admin are in the main file or in the WAL.
	if resp.SizeBytes+resp.WalBytes <= 0 {
		t.Fatalf("expected a non-zero size, got %+v", resp)
	}
}

func TestSystemDatabaseInMemoryIsUnavailable(t *testing.T) {
	resp := getSystemDatabase(t, ":memory:")
	if resp.Available || resp.SizeBytes != 0 || resp.WalBytes != 0 {
		t.Fatalf("an in-memory database has no file, got %+v", resp)
	}
}
