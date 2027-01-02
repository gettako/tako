package api

import (
	"strings"
	"testing"
)

func TestTakoProAPI(t *testing.T) {
	rig := newAlertRig(t)
	if rec := rig.request("GET", "/fugu/pro", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"installed":false`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	for _, method := range []string{"GET", "PUT", "POST"} {
		if rec := rig.request(method, "/fugu/pro/api/license", "{}"); rec.Code != 404 || !strings.Contains(rec.Body.String(), "not installed") {
			t.Errorf("%s = %d %s", method, rec.Code, rec.Body)
		}
	}
	if rec := rig.request("POST", "/fugu/pro/update", ""); rec.Code != 404 {
		t.Errorf("updating what is not there = %d %s", rec.Code, rec.Body)
	}
	// The agent is not connected, which the state tells.
	if rec := rig.request("POST", "/fugu/pro", ""); rec.Code != 202 || !strings.Contains(rec.Body.String(), `"installed":true`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("POST", "/fugu/pro/update", ""); rec.Code != 409 {
		t.Errorf("updating on an offline node = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("DELETE", "/fugu/pro", ""); rec.Code != 502 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestStatusPageDomain(t *testing.T) {
	rig := newAlertRig(t)
	service := rig.snapshotRig.service("none")
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, port) VALUES ('d1', ?, 'shop.example.com', 80)`, service.ID)
	for domain, want := range map[string]int{
		"Shop.example.com":   409,
		"*.example.com":      400,
		"status.localhost":   400,
		"status.example.com": 404, // it gets as far as Tako Pro, which is not installed
	} {
		if rec := rig.request("PUT", "/fugu/pro/api/page", `{"domain":"`+domain+`"}`); rec.Code != want {
			t.Errorf("%s = %d %s", domain, rec.Code, rec.Body)
		}
	}
	if rec := rig.request("PUT", "/fugu/pro/api/page", `{"domain":"status.example.com","password":"long enough"}`); rec.Code != 404 {
		t.Errorf("with a password = %d %s", rec.Code, rec.Body)
	}
	member := rig.as("member")
	for _, name := range []string{"pages", "mailings"} { // both name email addresses
		if code, body := member("GET", "/fugu/pro/api/"+name, ""); code != 403 {
			t.Errorf("a member reads %s: %d %s", name, code, body)
		}
	}
}
