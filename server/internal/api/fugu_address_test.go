package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFuguAddress(t *testing.T) {
	rig := newAlertRig(t)
	places := testCountryDB(t)
	SetCountryDB(places)
	SetNetworkDB(places)
	t.Cleanup(func() { SetNetworkDB(nil) })
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'image', 'nginx:1', 'healthy'), ('t', 'p', 'n1', 'api', 'api', 'image', 'nginx:1', 'healthy')`)
	for _, row := range []string{"'1', 's', 1000, '103.10.4.9'", "'2', 't', 2000, '103.10.4.9'", "'3', 't', 3000, '103.10.4.9'", "'4', 't', 4000, '103.10.4.8'"} {
		rig.exec(`INSERT INTO fugu_events (id, service_id, at, client_ip, action, method, host, path, rules) VALUES (` + row + `, 'blocked', 'GET', 'a.test', '/', '[]')`)
	}
	rec := rig.request("POST", "/fugu/address", `{"address":"103.10.4.9"}`)
	if want := `{"events":3,"services":[{"id":"t","name":"api","projectId":"p","events":2},{"id":"s","name":"web","projectId":"p","events":1}],"firstSeen":"1970-01-01T00:00:01Z","lastSeen":"1970-01-01T00:00:03Z","public":true,"country":"ID","asn":64500,"asOwner":"Example Hosting"}`; strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("%d %s\nwant %s", rec.Code, rec.Body, want)
	}
	if rec := rig.request("POST", "/fugu/address", `{"address":"10.0.0.1"}`); strings.TrimSpace(rec.Body.String()) != `{"events":0,"services":[],"public":false}` {
		t.Errorf("one never seen = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("POST", "/fugu/address", `{"address":"x"}`); rec.Code != 400 {
		t.Errorf("no address = %d", rec.Code)
	}
}

func TestFuguReputation(t *testing.T) {
	rig := newAlertRig(t)
	const key = "an-operators-cti-key"
	var asked []string
	status, body := 200, `{"reputation":"malicious","behaviors":[{"label":"HTTP Scan"}],"classifications":{"classifications":[{"label":"VPN"}],"false_positives":[]},"history":{"first_seen":"2026-01-02T00:00:00","last_seen":"2026-12-30T00:00:00"}}`
	cti := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+r.Header.Get("x-api-key"))
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(cti.Close)
	before := ctiURL
	ctiURL = cti.URL + "/"
	t.Cleanup(func() { ctiURL = before; clear(reputations.known) })
	ask := func(address string) *httptest.ResponseRecorder {
		return rig.request("POST", "/fugu/address/reputation", `{"address":"`+address+`"}`)
	}

	if rec := ask("103.10.4.9"); rec.Code != 409 || len(asked) != 0 {
		t.Errorf("without a key = %d %s, asked %v", rec.Code, rec.Body, asked)
	}
	if rec := rig.request("PUT", "/settings/"+ctiKeySetting, `{"value":"`+key+`"}`); rec.Code != 200 || strings.Contains(rec.Body.String(), key) {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{"/settings", "/settings/" + ctiKeySetting, "/fugu", "/audit-logs"} {
		if rec := rig.request("GET", path, ""); rec.Code != 200 || strings.Contains(rec.Body.String(), key) {
			t.Errorf("%s = %d %s", path, rec.Code, rec.Body)
		}
	}
	if stored, err := rig.orch.Queries().GetSetting(t.Context(), ctiKeySetting); err != nil || !strings.Contains(stored.Value, "enc:v1:") {
		t.Errorf("stored as %q %v", stored.Value, err)
	}
	if rec := rig.request("GET", "/fugu", ""); !strings.Contains(rec.Body.String(), `"ctiKey":true`) {
		t.Errorf("overview = %s", rec.Body)
	}

	want := `{"reputation":"malicious","behaviors":["HTTP Scan"],"tags":["VPN"],"firstSeen":"2026-01-02T00:00:00","lastSeen":"2026-12-30T00:00:00"}`
	for range 2 { // the second is not asked again
		if rec := ask("103.10.4.9"); strings.TrimSpace(rec.Body.String()) != want {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	}
	if len(asked) != 1 || asked[0] != "/103.10.4.9 "+key {
		t.Errorf("asked %v", asked)
	}
	if rec := ask("10.0.0.1"); rec.Code != 400 || len(asked) != 1 {
		t.Errorf("a private one = %d, asked %v", rec.Code, asked)
	}
	// Nothing about a deleted address stays.
	rig.request("POST", "/fugu/events/forget", `{"address":"103.10.4.9"}`)
	if ask("103.10.4.9"); len(asked) != 2 {
		t.Errorf("after it was deleted, asked %v", asked)
	}

	for code, text := range map[int]string{403: "refused the CTI key", 429: "no lookups left", 500: "status 500"} {
		status = code
		if rec := ask("103.10.4.1"); rec.Code != 502 || !strings.Contains(rec.Body.String(), text) || strings.Contains(rec.Body.String(), key) {
			t.Errorf("%d = %d %s", code, rec.Code, rec.Body)
		}
	}
	status = 404
	if rec := ask("103.10.4.1"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"reputation":"unknown"`) {
		t.Errorf("one CrowdSec never saw = %d %s", rec.Code, rec.Body)
	}

	rig.request("PUT", "/settings/"+ctiKeySetting, `{"value":""}`)
	if rec := rig.request("GET", "/fugu", ""); !strings.Contains(rec.Body.String(), `"ctiKey":false`) {
		t.Errorf("after the key was removed = %s", rec.Body)
	}
}
