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
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func TestNotificationTestUsesStoredTelegramToken(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	router := newTestRouter(t, dbConn, orch)

	enc, err := security.Encrypt("999:stored")
	if err != nil {
		t.Fatal(err)
	}
	value, _ := json.Marshal(map[string]any{"telegramBotToken": enc})
	if _, err := orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: "platform_settings", Value: string(value)}); err != nil {
		t.Fatal(err)
	}

	var gotPath string
	telegram := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
	}))
	defer telegram.Close()
	prev := telegramAPIBase
	telegramAPIBase = telegram.URL
	defer func() { telegramAPIBase = prev }()

	payload, _ := json.Marshal(TestNotificationRequest{TelegramBotToken: redactedSettingValue, TelegramChatID: "-1"})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader(payload)))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if gotPath != "/bot999:stored/sendMessage" {
		t.Fatalf("the masked token was not replaced by the stored one: %q", gotPath)
	}
}
