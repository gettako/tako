package api

import (
	"net/http"
	"strings"
	"testing"
)

// #634
func TestMailServerRoutes(t *testing.T) {
	rig := newAlertRig(t)
	const path = "/settings/mail-server"
	if rec := rig.request(http.MethodGet, path, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"host":""`) {
		t.Errorf("without one = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request(http.MethodPut, path, `{"host":"127.0.0.1","port":0,"from":"a@example.com"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a wrong one = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request(http.MethodPut, path, `{"host":"127.0.0.1","port":1,"user":"u","password":"s3cret","from":"a@example.com"}`); rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{path, "/settings", "/settings/mail_server"} {
		body := rig.request(http.MethodGet, path, "").Body.String()
		if !strings.Contains(body, "127.0.0.1") || strings.Contains(body, "s3cret") || strings.Contains(body, "enc:v1:") {
			t.Errorf("%s shows %s", path, body)
		}
	}
	// It would go around the check that a password stays with its server.
	if rec := rig.request(http.MethodPut, "/settings/mail_server", `{"value":{}}`); rec.Code != http.StatusBadRequest {
		t.Errorf("saved as a plain setting = %d", rec.Code)
	}
	rec := rig.request(http.MethodPost, "/settings/notifications/test", `{"emailRecipients":"me@example.com"}`)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "Email (") {
		t.Errorf("test = %d %s", rec.Code, rec.Body)
	}
	member := rig.as("member")
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		if code, _ := member(method, path, "{}"); code != http.StatusForbidden {
			t.Errorf("a member may %s: %d", method, code)
		}
	}
}
