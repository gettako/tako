package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #356: several settings are saved together or not at all, and a failure is not a success.
func TestSavingSeveralSettingsIsAllOrNothing(t *testing.T) {
	rig := newAlertRig(t)
	rig.set("preview_retention", map[string]any{"days": 1})
	rig.exec(`CREATE TRIGGER refuse BEFORE UPDATE ON cluster_settings WHEN NEW.key = 'preview_retention' BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	body := `{"network_settings":{"a":1},"live_map_settings":{"a":1},"notifications":{"a":1},"preview_retention":{"days":9}}`
	rec := rig.request(http.MethodPost, "/settings", body)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"error"`) || strings.Contains(rec.Body.String(), "success") {
		t.Fatalf("a failed save = %d %s", rec.Code, rec.Body)
	}
	if saved := rig.request(http.MethodGet, "/settings", "").Body.String(); strings.Contains(saved, "network_settings") || strings.Contains(saved, "live_map_settings") || strings.Contains(saved, `"notifications"`) {
		t.Fatalf("part of it was saved: %s", saved)
	}
	rig.exec(`DROP TRIGGER refuse`)
	if rec := rig.request(http.MethodPost, "/settings", body); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if saved := rig.request(http.MethodGet, "/settings", "").Body.String(); !strings.Contains(saved, "network_settings") || !strings.Contains(saved, `"days":9`) {
		t.Fatalf("not everything was saved: %s", saved)
	}
}

// #356: the console's domain is only in use once Traefik has its route.
func TestSavingADomainReportsAnUnwritableRoute(t *testing.T) {
	rig := newAlertRig(t)
	previous := consoleTraefikDir
	consoleTraefikDir = t.TempDir()
	t.Cleanup(func() { consoleTraefikDir = previous })
	save := func(method, path, body string) *httptest.ResponseRecorder { return rig.request(method, path, body) }

	if rec := save(http.MethodPut, "/settings/domain_settings", `{"value":{"domain":"console.example.com"}}`); rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	route := filepath.Join(consoleTraefikDir, "tako.yml")
	if raw, err := os.ReadFile(route); err != nil || !strings.Contains(string(raw), "console.example.com") {
		t.Fatalf("route = %s (%v)", raw, err)
	}
	// A folder in its place cannot be written, whoever runs the test.
	if err := os.Remove(route); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(route, 0o755); err != nil {
		t.Fatal(err)
	}
	for method, req := range map[string][2]string{
		http.MethodPut:  {"/settings/domain_settings", `{"value":{"domain":"two.example.com"}}`},
		http.MethodPost: {"/settings", `{"domain_settings":{"domain":"two.example.com"}}`},
	} {
		if rec := save(method, req[0], req[1]); rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "route could not be written") {
			t.Errorf("%s = %d %s", method, rec.Code, rec.Body)
		}
	}
}

// #284: an admin reads the webhook URLs back as they were saved, so saving and testing them again
// works. Only the bot token is masked, and both accept the mask for it.
func TestAdminsReadWebhookURLsBackUnmasked(t *testing.T) {
	rig := newAlertRig(t)
	telegram := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot1:token/sendMessage" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer telegram.Close()
	previous := telegramAPIBase
	telegramAPIBase = telegram.URL
	t.Cleanup(func() { telegramAPIBase = previous })

	settings := `{"notificationsEnabled":true,"webhookUrl":"` + rig.hookURL + `/discord","slackWebhookUrl":"` + rig.hookURL + `/slack","telegramEnabled":true,"telegramBotToken":"1:token","telegramChatId":"5"}`
	for range 2 {
		if rec := rig.request(http.MethodPut, "/settings/platform_settings", `{"value":`+settings+`}`); rec.Code != http.StatusOK {
			t.Fatalf("save = %d %s", rec.Code, rec.Body)
		}
		var read struct {
			Platform map[string]any `json:"platform_settings"`
		}
		if err := json.Unmarshal(rig.request(http.MethodGet, "/settings", "").Body.Bytes(), &read); err != nil {
			t.Fatal(err)
		}
		if read.Platform["webhookUrl"] != rig.hookURL+"/discord" || read.Platform["slackWebhookUrl"] != rig.hookURL+"/slack" || read.Platform["telegramBotToken"] != secretMask {
			t.Fatalf("read back %v", read.Platform)
		}
		raw, _ := json.Marshal(read.Platform)
		settings = string(raw) // what the console saves and tests next
		rec := rig.request(http.MethodPost, "/settings/notifications/test", settings)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"ok":false`) {
			t.Fatalf("test = %d %s", rec.Code, rec.Body)
		}
	}
}

// #339: a channel that failed is named even when another one worked.
func TestNotificationTestNamesTheFailedChannels(t *testing.T) {
	rig := newAlertRig(t)
	broken := httptest.NewServer(http.NotFoundHandler())
	defer broken.Close()
	type answer struct {
		OK             bool
		Message, Error string
		Results        []NotificationChannelResult
	}
	send := func(body string) (int, answer) {
		rec := rig.request(http.MethodPost, "/settings/notifications/test", body)
		var a answer
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
		return rec.Code, a
	}
	code, a := send(`{"webhookUrl":"` + rig.hookURL + `","slackWebhookUrl":"` + broken.URL + `"}`)
	if code != http.StatusOK || !a.OK || len(a.Results) != 2 || a.Results[1].OK || !strings.Contains(a.Message, "Failed: Slack Webhook (HTTP 404)") {
		t.Errorf("one failed = %d %+v", code, a)
	}
	broken.Close()
	code, a = send(`{"slackWebhookUrl":"` + broken.URL + `/secret"}`)
	if code != http.StatusBadGateway || a.OK || !strings.Contains(a.Error, "Slack Webhook (") || strings.Contains(a.Error, "secret") {
		t.Errorf("all failed = %d %+v", code, a)
	}
}
