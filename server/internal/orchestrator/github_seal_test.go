package orchestrator_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gettako.dev/tako/internal/github"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

func storedApp(t *testing.T, get func() string) github.AppConfig {
	t.Helper()
	var c github.AppConfig
	if err := json.Unmarshal([]byte(get()), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// Credentials saved in plaintext by an older version are encrypted at startup, once, and still decrypt to the same values.
func TestSealGitHubAppConfigMigratesPlaintext(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()

	plain := github.AppConfig{AppID: 7, Slug: "tako-x", Connected: true, ClientSecret: "cs-secret", WebhookSecret: "wh-secret", PrivateKey: "-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----"}
	raw, _ := json.Marshal(plain)
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "github_app_config", Value: string(raw)})
	read := func() string { r, _ := orch.Queries().GetSetting(ctx, "github_app_config"); return r.Value }

	changed, err := orch.SealGitHubAppConfig(ctx)
	if err != nil || !changed {
		t.Fatalf("first run: changed=%v err=%v", changed, err)
	}
	for _, leak := range []string{"cs-secret", "wh-secret", "BEGIN RSA"} {
		if strings.Contains(read(), leak) {
			t.Fatalf("%q still stored in plaintext: %s", leak, read())
		}
	}
	got := storedApp(t, read)
	for name, pair := range map[string][2]string{"client": {got.ClientSecret, plain.ClientSecret}, "webhook": {got.WebhookSecret, plain.WebhookSecret}, "key": {got.PrivateKey, plain.PrivateKey}} {
		if !strings.HasPrefix(pair[0], "enc:v1:") {
			t.Fatalf("%s not encrypted: %q", name, pair[0])
		}
		if dec, _ := security.Decrypt(pair[0]); dec != pair[1] {
			t.Fatalf("%s does not decrypt to the original", name)
		}
	}
	if got.AppID != 7 || got.Slug != "tako-x" || !got.Connected {
		t.Fatalf("other fields must survive: %+v", got)
	}

	before := read()
	if changed, err := orch.SealGitHubAppConfig(ctx); err != nil || changed || read() != before {
		t.Fatalf("second run must change nothing: changed=%v err=%v", changed, err)
	}

	// Nothing stored, or an empty disconnected config: nothing to do.
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "github_app_config", Value: "{}"})
	if changed, err := orch.SealGitHubAppConfig(ctx); err != nil || changed {
		t.Fatalf("empty config: changed=%v err=%v", changed, err)
	}
}
