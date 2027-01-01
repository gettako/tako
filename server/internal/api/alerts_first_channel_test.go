package api

import (
	"net/http"
	"strings"
	"testing"
)

// #689: a new installation has the switch off, so whoever only filled in a channel heard nothing.
func TestTheFirstChannelTurnsAlertsOn(t *testing.T) {
	rig := newAlertRig(t)
	save := func(settings string) {
		t.Helper()
		if rec := rig.request(http.MethodPut, "/settings/platform_settings", `{"value":`+settings+`}`); rec.Code != http.StatusOK {
			t.Fatalf("save = %d %s", rec.Code, rec.Body)
		}
	}
	isOn := func() bool {
		t.Helper()
		return strings.Contains(rig.request(http.MethodGet, "/settings/platform_settings", "").Body.String(), `"notificationsEnabled":true`)
	}

	for name, channel := range map[string]string{
		"discord":  `"webhookUrl":"` + rig.hookURL + `"`,
		"slack":    `"slackWebhookUrl":"` + rig.hookURL + `"`,
		"telegram": `"telegramEnabled":true,"telegramBotToken":"1:token","telegramChatId":"5"`,
		"webhook":  `"alertWebhookUrl":"` + rig.hookURL + `"`,
		"email":    `"emailRecipients":"ops@example.com"`,
	} {
		rig.exec(`DELETE FROM cluster_settings WHERE key = 'platform_settings'`)
		save(`{` + channel + `}`)
		if !isOn() {
			t.Errorf("%s as the first setting leaves alerts off", name)
		}
		// Another page of the settings saved the switch before, as off.
		save(`{"notificationsEnabled":false}`)
		save(`{"notificationsEnabled":false,` + channel + `}`)
		if !isOn() {
			t.Errorf("%s as the first channel leaves alerts off", name)
		}
	}

	save(`{"notificationsEnabled":false,"heartbeatUrl":"` + rig.hookURL + `","telegramEnabled":true}`)
	if isOn() {
		t.Error("a heartbeat and a Telegram bot without a token are no channel")
	}

	save(`{"notificationsEnabled":false,"webhookUrl":"` + rig.hookURL + `"}`)
	rig.disk(91)
	rig.expect(rig.run(10), "is at 91%")

	// Turned off later, it stays off.
	save(`{"notificationsEnabled":false,"webhookUrl":"` + rig.hookURL + `"}`)
	save(`{"notificationsEnabled":false,"webhookUrl":"` + rig.hookURL + `","emailRecipients":"ops@example.com"}`)
	if isOn() {
		t.Error("saving another channel turned alerts on again")
	}
}
