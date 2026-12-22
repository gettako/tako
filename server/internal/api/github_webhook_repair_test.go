package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	gh "gettako.dev/tako/internal/github"
)

// An app registered with the old webhook path heals itself; any other URL is left alone.
func TestRepairGitHubWebhookURL(t *testing.T) {
	for _, tc := range []struct {
		current string
		want    string // "" = no PATCH expected
	}{
		{"https://tako.example.com/api/webhooks/github", "https://tako.example.com/api/v1/webhooks/github"},
		{"https://tako.example.com/api/v1/webhooks/github", ""},
		{"https://hooks.example.com/custom", ""},
	} {
		var patched string
		fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/app/hook/config" || r.Header.Get("Authorization") != "Bearer jwt" {
				t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			}
			if r.Method == http.MethodPatch {
				b, _ := io.ReadAll(r.Body)
				var body struct{ URL string }
				_ = json.Unmarshal(b, &body)
				patched = body.URL
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"url": tc.current})
		}))
		old := gh.APIBaseURL
		gh.APIBaseURL = fake.URL
		repairGitHubWebhookURL(context.Background(), &http.Client{Timeout: 5 * time.Second}, "jwt")
		gh.APIBaseURL = old
		fake.Close()
		if patched != tc.want {
			t.Errorf("current %q: patched %q, want %q", tc.current, patched, tc.want)
		}
	}
}
