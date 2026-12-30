package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
)

// Validate in the Compose and Traefik editors: the rules of a save, with nothing saved (#481).
func TestCheckYAML(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatal(err)
	}
	router := newTestRouter(t, dbConn, orchestrator.New(dbConn, events.NewBus(), "test-secret"))

	check := func(body map[string]string) (int, string) {
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/yaml/check", bytes.NewReader(b)))
		return rec.Code, rec.Body.String()
	}

	for _, tc := range []struct {
		body map[string]string
		code int
		want string
	}{
		{map[string]string{"kind": "compose", "content": "services:\n  web:\n    image: nginx\n"}, 200, `"valid":true`},
		{map[string]string{"kind": "compose", "content": "\n\nservices:\n  web:\n   image: nginx\n    ports: []\n"}, 400, "line 6"},
		{map[string]string{"kind": "compose", "content": "volumes: {}\n"}, 400, "services"},
		{map[string]string{"kind": "traefik", "name": "mine.yml", "content": "http:\n  routers: {}\n"}, 200, `"valid":true`},
		{map[string]string{"kind": "traefik", "name": "mine.yml", "content": "http:\n  a: b: c\n"}, 400, "line 2"},
		{map[string]string{"kind": "traefik", "name": "mine.yml", "content": "a: 1\na: 2\n"}, 400, "already defined"},
		// Traefik reads its dynamic files through templates, as a save does.
		{map[string]string{"kind": "traefik", "name": "mine.yml", "content": "a{{ 1 }}: b: c\n"}, 200, `"valid":true`},
		{map[string]string{"kind": "other", "content": "a: 1\n"}, 400, "kind"},
		{map[string]string{"kind": "compose", "content": strings.Repeat("a", 512*1024+1)}, 400, "512KB"},
	} {
		code, body := check(tc.body)
		if code != tc.code || !strings.Contains(body, tc.want) {
			t.Errorf("%v: %d %s, want %d with %q", tc.body["content"][:min(40, len(tc.body["content"]))], code, body, tc.code, tc.want)
		}
	}
}
