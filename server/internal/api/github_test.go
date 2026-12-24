package api_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

func TestGitHubAppAPI(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()
	hub := newFakeGitHub(t)
	hub.repos = map[int64][]string{54321: {"TakoAdmin/backend-api"}}

	// 1. GET /api/v1/github/manifest
	t.Run("Generate Manifest", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/github/manifest?baseUrl=https://tako.example.com&appName=takocluster", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var manifest api.GitHubAppManifest
		if err := json.NewDecoder(rec.Body).Decode(&manifest); err != nil {
			t.Fatalf("failed to decode manifest: %v", err)
		}

		if manifest.Name != "takocluster" {
			t.Errorf("expected name takocluster, got %s", manifest.Name)
		}
		if manifest.URL != "https://tako.example.com" {
			t.Errorf("expected url https://tako.example.com, got %s", manifest.URL)
		}
		if manifest.HookAttributes.URL != "https://tako.example.com/api/v1/webhooks/github" {
			t.Errorf("expected webhook url, got %s", manifest.HookAttributes.URL)
		}
		if bytes.Contains(rec.Body.Bytes(), []byte(`"slug"`)) {
			t.Errorf("manifest json must not contain slug field (GitHub App manifest rejects slug)")
		}
		if manifest.SetupURL != "https://tako.example.com/settings?tab=git&setup_action=installed" {
			t.Errorf("unexpected setup_url %q", manifest.SetupURL)
		}
		// Without this GitHub only redirects after the first install; configuring an existing
		// installation strands the user on a GitHub error page.
		if !manifest.SetupOnUpdate {
			t.Errorf("setup_on_update must be true so updates return to Tako")
		}
		if manifest.DefaultPermissions["contents"] != "read" {
			t.Errorf("expected contents:read permission")
		}
		for _, ev := range manifest.DefaultEvents {
			if ev == "installation" || ev == "installation_repositories" {
				t.Errorf("default_events must not contain lifecycle event %s (rejected by GitHub)", ev)
			}
		}
	})

	// #399: GitHub returns to Tako after an install and after an update, whatever the origin.
	t.Run("Manifest Return Per Origin", func(t *testing.T) {
		for base, want := range map[string]string{
			"https://tako.example.com/": "https://tako.example.com/settings?tab=git&setup_action=installed",
			"http://localhost:3000":     "http://localhost:3000/settings?tab=git&setup_action=installed",
			"http://203.0.113.7:3000":   "http://203.0.113.7:3000/settings?tab=git&setup_action=installed",
		} {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/github/manifest?baseUrl="+base, nil))
			var m struct {
				SetupURL      string `json:"setup_url"`
				SetupOnUpdate bool   `json:"setup_on_update"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&m); err != nil {
				t.Fatal(err)
			}
			if m.SetupURL != want || !m.SetupOnUpdate {
				t.Errorf("%s: setup_url %q, setup_on_update %v", base, m.SetupURL, m.SetupOnUpdate)
			}
		}
	})

	// 2. GET /api/v1/github/app (Initially disconnected)
	t.Run("Initially Disconnected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/github/app", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}

		var res map[string]any
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res["connected"] != false {
			t.Fatalf("expected connected false, got %+v", res)
		}
	})

	// 3. POST /api/v1/github/manifest/convert
	var appID int64
	t.Run("Convert Manifest Code", func(t *testing.T) {
		payload := map[string]string{"code": "real-code"}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/github/manifest/convert", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
		}

		var res api.GitHubAppPublicResponse
		if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode converted app response: %v", err)
		}

		if res.AppID <= 0 || !res.Connected {
			t.Fatalf("invalid converted app: %+v", res)
		}
		if res.InstallURL == "" {
			t.Fatalf("expected installUrl to be populated")
		}
		appID = res.AppID
	})

	// 4. GET /api/v1/github/app (Now connected)
	t.Run("Get Connected App", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/github/app", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}

		var res api.GitHubAppPublicResponse
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res.AppID != appID || !res.Connected {
			t.Fatalf("expected connected app %d, got %+v", appID, res)
		}
	})

	// 5. POST /api/v1/github/installations/sync
	t.Run("Sync Installations", func(t *testing.T) {
		payload := map[string]int64{"installationId": 54321}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/github/installations/sync", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var repos []map[string]any
		_ = json.NewDecoder(rec.Body).Decode(&repos)
		if len(repos) == 0 {
			t.Fatalf("expected synced repos to be returned")
		}
	})

	// 6. POST /api/v1/webhooks/github (Ping)
	t.Run("Webhook Ping", func(t *testing.T) {
		setting, _ := orch.Queries().GetSetting(ctx, "github_app_config")
		var cfg struct {
			WebhookSecret string `json:"webhookSecret"`
		}
		_ = json.Unmarshal([]byte(setting.Value), &cfg)

		pingBody := []byte(`{}`)
		mac := hmac.New(sha256.New, []byte(storedWebhookSecret(t, cfg.WebhookSecret)))
		mac.Write(pingBody)
		sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(pingBody))
		req.Header.Set("X-GitHub-Event", "ping")
		req.Header.Set("X-Hub-Signature-256", sig)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		var res map[string]any
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res["status"] != "ok" {
			t.Fatalf("expected status ok for ping, got %+v", res)
		}
	})

	// 7. POST /api/v1/webhooks/github (Push event triggers deploy)
	t.Run("Webhook Push Trigger Deploy", func(t *testing.T) {
		setting, _ := orch.Queries().GetSetting(ctx, "github_app_config")
		var cfg struct {
			WebhookSecret string `json:"webhookSecret"`
		}
		_ = json.Unmarshal([]byte(setting.Value), &cfg)

		_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
			ID:          "prj-gh-test",
			Name:        "GH Project",
			Slug:        "gh-project",
			Environment: "production",
			Status:      "healthy",
			Tags:        "[]",
		})
		srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
			ProjectID:  "prj-gh-test",
			NodeID:     "node-control",
			Name:       "GH Service",
			Slug:       "gh-service",
			Type:       "app",
			Repository: "https://github.com/TakoAdmin/backend-api.git",
			Branch:     "main",
		})
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}
		markDeployed(t, orch, srv.ID)

		pushBody := []byte(`{
			"ref": "refs/heads/main",
			"repository": {
				"clone_url": "https://github.com/TakoAdmin/backend-api.git",
				"full_name": "TakoAdmin/backend-api"
			},
			"head_commit": {
				"id": "commit9876543210",
				"message": "fix: update production api"
			}
		}`)

		mac := hmac.New(sha256.New, []byte(storedWebhookSecret(t, cfg.WebhookSecret)))
		mac.Write(pushBody)
		sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(pushBody))
		req.Header.Set("X-GitHub-Event", "push")
		req.Header.Set("X-Hub-Signature-256", sig)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var res map[string]any
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if res["deployed"] != true || res["serviceId"] != srv.ID {
			t.Fatalf("expected automated deployment triggered, got %+v", res)
		}
	})

	// 8. DELETE /api/v1/github/app (Disconnect)
	t.Run("Disconnect App", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/github/app", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		// Verify disconnected
		reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/github/app", nil)
		recGet := httptest.NewRecorder()
		router.ServeHTTP(recGet, reqGet)

		var res map[string]any
		_ = json.NewDecoder(recGet.Body).Decode(&res)
		if res["connected"] != false {
			t.Fatalf("expected connected false after disconnect, got %+v", res)
		}
	})

	// 9. Webhook signature enforcement test
	t.Run("Webhook Signature Enforcement", func(t *testing.T) {
		secret := "my-webhook-secret"
		_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
			Key:   "github_webhook_secret",
			Value: secret,
		})

		body := []byte(`{"zen":"hello"}`)
		// Missing signature -> must be 401
		reqUnsigned := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(body))
		reqUnsigned.Header.Set("X-GitHub-Event", "ping")
		recUnsigned := httptest.NewRecorder()
		router.ServeHTTP(recUnsigned, reqUnsigned)
		if recUnsigned.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unsigned webhook, got %d", recUnsigned.Code)
		}

		// Invalid signature -> must be 401
		reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(body))
		reqBad.Header.Set("X-GitHub-Event", "ping")
		reqBad.Header.Set("X-Hub-Signature-256", "sha256=invalid")
		recBad := httptest.NewRecorder()
		router.ServeHTTP(recBad, reqBad)
		if recBad.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for bad signature, got %d", recBad.Code)
		}

		// Valid signature -> must be 200
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		validSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

		reqValid := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(body))
		reqValid.Header.Set("X-GitHub-Event", "ping")
		reqValid.Header.Set("X-Hub-Signature-256", validSig)
		recValid := httptest.NewRecorder()
		router.ServeHTTP(recValid, reqValid)
		if recValid.Code != http.StatusOK {
			t.Fatalf("expected 200 for valid signature, got %d: %s", recValid.Code, recValid.Body.String())
		}
	})
}

// The webhook secret is stored encrypted; tests sign with the decrypted value.
func storedWebhookSecret(t *testing.T, stored string) string {
	t.Helper()
	if !strings.HasPrefix(stored, "enc:v1:") {
		t.Fatalf("webhook secret must be stored encrypted, got %q", stored)
	}
	plain, err := security.Decrypt(stored)
	if err != nil {
		t.Fatal(err)
	}
	return plain
}
