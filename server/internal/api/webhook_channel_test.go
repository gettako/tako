package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
)

type hookRequest struct {
	signature string
	body      []byte
	msg       map[string]any
}

func (h hookRequest) signedWith(secret string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(h.body)
	return h.signature == "sha256="+hex.EncodeToString(mac.Sum(nil))
}

// newHook answers with *status and passes on what it got.
func newHook(t *testing.T, status *int) (string, chan hookRequest) {
	got := make(chan hookRequest, 100)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := hookRequest{signature: r.Header.Get("X-Tako-Signature")}
		h.body, _ = io.ReadAll(r.Body)
		_ = json.Unmarshal(h.body, &h.msg)
		w.WriteHeader(*status)
		got <- h
	}))
	t.Cleanup(hook.Close)
	return hook.URL, got
}

// #542: any URL can take alerts and deployment results, signed, with the retries of the other channels.
func TestWebhookChannel(t *testing.T) {
	rig := newAlertRig(t)
	status := http.StatusInternalServerError
	url, got := newHook(t, &status)
	rig.set("platform_settings", map[string]any{"notificationsEnabled": true, "alertWebhookUrl": url, "alertWebhookSecret": "s3cret"})

	rig.disk(91)
	rig.run(6)
	if len(got) == 0 {
		t.Fatal("the webhook got no alert")
	}
	failures, err := rig.orch.NotificationFailures(context.Background())
	if err != nil || len(failures) != 1 || failures[0].Channel != "Webhook" {
		t.Fatalf("failures = %+v, %v", failures, err)
	}
	for len(got) > 0 {
		<-got
	}
	status = http.StatusOK
	rig.run(30)
	if len(got) != 1 {
		t.Fatalf("after it recovered the webhook got %d alerts, want 1", len(got))
	}
	alert := <-got
	if !alert.signedWith("s3cret") {
		t.Errorf("signature %q does not match the body", alert.signature)
	}
	if title, _ := alert.msg["title"].(string); alert.msg["event"] != "alert" || !strings.Contains(title, "is at 91%") || alert.msg["sentAt"] == nil {
		t.Errorf("alert = %s", alert.body)
	}

	rig.orch.DispatchDeploymentNotification(context.Background(), orchestrator.DeploymentNotificationData{
		ServiceName: "web", Status: "failed", Branch: "main", CommitHash: "abc", ErrorMsg: "build failed",
	})
	dep := <-got
	if !dep.signedWith("s3cret") || dep.msg["event"] != "deployment" || dep.msg["service"] != "web" || dep.msg["status"] != "failed" || dep.msg["error"] != "build failed" {
		t.Errorf("deployment = %s", dep.body)
	}
}

func TestWebhookSettingsAreStoredEncryptedAndCanBeTested(t *testing.T) {
	rig := newAlertRig(t)
	status := http.StatusOK
	url, got := newHook(t, &status)
	body := `{"alertWebhookUrl":"` + url + `","alertWebhookSecret":"s3cret","heartbeatUrl":"` + url + `/beat"}`
	if rec := rig.request(http.MethodPut, "/settings/platform_settings", `{"value":`+body+`}`); rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	row, err := rig.orch.Queries().GetSetting(context.Background(), "platform_settings")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.Value, url) || strings.Contains(row.Value, "s3cret") {
		t.Errorf("stored in the clear: %s", row.Value)
	}
	read := rig.request(http.MethodGet, "/settings", "").Body.String()
	if !strings.Contains(read, url+"/beat") || strings.Contains(read, "s3cret") {
		t.Errorf("an admin reads %s", read)
	}

	// The console sends the masked secret back.
	rec := rig.request(http.MethodPost, "/settings/notifications/test", `{"alertWebhookUrl":"`+url+`","alertWebhookSecret":"`+secretMask+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("test = %d %s", rec.Code, rec.Body)
	}
	if h := <-got; !h.signedWith("s3cret") || h.msg["event"] != "test" {
		t.Errorf("test message = %q %s", h.signature, h.body)
	}
	status = http.StatusTeapot
	rec = rig.request(http.MethodPost, "/settings/notifications/test", `{"alertWebhookUrl":"`+url+`"}`)
	if h := <-got; h.signature != "" {
		t.Errorf("signed without a secret: %q", h.signature)
	}
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "Webhook (HTTP 418)") {
		t.Errorf("a refused test = %d %s", rec.Code, rec.Body)
	}
}

// #542: the heartbeat says that alerts work, so it stops with them, and does not need a channel.
func TestHeartbeat(t *testing.T) {
	rig := newAlertRig(t)
	status := http.StatusOK
	url, got := newHook(t, &status)
	ctx := context.Background()

	rig.set("platform_settings", map[string]any{"notificationsEnabled": false, "heartbeatUrl": url})
	checkAlerts(ctx, rig.orch, rig.now)
	if len(got) != 1 {
		t.Fatalf("%d calls, want 1", len(got))
	}
	<-got

	status = http.StatusNotFound
	checkAlerts(ctx, rig.orch, rig.now)
	<-got
	failures, err := rig.orch.NotificationFailures(ctx)
	if err != nil || len(failures) != 1 || failures[0].Channel != "Heartbeat URL" || failures[0].Error != "HTTP 404" {
		t.Errorf("failures = %+v, %v", failures, err)
	}

	rig.exec(`ALTER TABLE alert_states RENAME TO gone`)
	checkAlerts(ctx, rig.orch, rig.now)
	if len(got) != 0 {
		t.Error("the heartbeat went on although the alerts could not be checked")
	}
}
