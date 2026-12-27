package api

import (
	"strings"
	"testing"
)

func TestFuguProAPI(t *testing.T) {
	rig := newAlertRig(t)
	if rec := rig.request("GET", "/fugu/pro", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"installed":false`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	for _, method := range []string{"GET", "PUT", "POST"} {
		if rec := rig.request(method, "/fugu/pro/api/licence", "{}"); rec.Code != 404 || !strings.Contains(rec.Body.String(), "not installed") {
			t.Errorf("%s = %d %s", method, rec.Code, rec.Body)
		}
	}
	// The agent is not connected, which the state tells.
	if rec := rig.request("POST", "/fugu/pro", ""); rec.Code != 202 || !strings.Contains(rec.Body.String(), `"installed":true`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("DELETE", "/fugu/pro", ""); rec.Code != 502 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
