package api

import (
	"strings"
	"testing"
)

func TestDeployLimitsAPI(t *testing.T) {
	rig := newAlertRig(t)
	is := func(method, body string, code int, want string) {
		t.Helper()
		if rec := rig.request(method, "/nodes/n1/deploy-limits", body); rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s %s = %d %s", method, body, rec.Code, rec.Body)
		}
	}
	is("GET", "", 200, `{"minFreeDiskMb":1024,"minFreeMemoryMb":100}`)
	for _, bad := range []string{`{`, `{"minFreeDiskMb":5}`, `{"minFreeDiskMb":-1,"minFreeMemoryMb":0}`, `{"minFreeDiskMb":0,"minFreeMemoryMb":9999999}`} {
		is("PUT", bad, 400, "")
	}
	is("PUT", `{"minFreeDiskMb":0,"minFreeMemoryMb":256}`, 200, `"minFreeMemoryMb":256`)
	is("GET", "", 200, `{"minFreeDiskMb":0,"minFreeMemoryMb":256}`)
	if rec := rig.request("GET", "/nodes/none/deploy-limits", ""); rec.Code != 404 {
		t.Errorf("no such node = %d", rec.Code)
	}
}
