package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
)

// domainSettings returns what is stored, with the token decrypted.
func domainSettings(t *testing.T, orch *orchestrator.Orchestrator) map[string]any {
	t.Helper()
	row, err := orch.Queries().GetSetting(context.Background(), "domain_settings")
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal([]byte(row.Value), &stored); err != nil {
		t.Fatal(err)
	}
	if token, _ := stored["cloudflareApiToken"].(string); token != "" {
		if stored["cloudflareApiToken"], err = security.Decrypt(token); err != nil {
			t.Fatal(err)
		}
	}
	return stored
}

// #309: the console saves only the fields of its form.
func TestSavingTheDomainKeepsItsVerifiedState(t *testing.T) {
	state := map[string]any{"dnsVerified": true, "sslActive": true, "sslStatus": "active", "sslIssuer": "R11", "sslExpiresAt": "2027-01-01T00:00:00Z"}
	saves := map[string]func(hubRig, string) int{
		"put": func(r hubRig, v string) int {
			code, _ := r.call(http.MethodPut, "/api/v1/settings/domain_settings", `{"value":`+v+`}`)
			return code
		},
		"batch": func(r hubRig, v string) int {
			code, _ := r.call(http.MethodPost, "/api/v1/settings", `{"domain_settings":`+v+`}`)
			return code
		},
	}
	for name, save := range saves {
		t.Run(name, func(t *testing.T) {
			h, orch := setupTestRouter(t)
			rig := hubRig{t: t, h: h, orch: orch}
			first := map[string]any{"domain": "console.example.com", "cloudflareApiToken": "cf-token", "customDnsIp": "203.0.113.7"}
			for k, v := range state {
				first[k] = v
			}
			b, _ := json.Marshal(first)
			if code := save(rig, string(b)); code != http.StatusOK {
				t.Fatalf("first save = %d", code)
			}

			if code := save(rig, `{"domain":"https://Console.example.com/","customDnsIp":"203.0.113.8"}`); code != http.StatusOK {
				t.Fatalf("second save = %d", code)
			}
			got := domainSettings(t, orch)
			for k, v := range state {
				if got[k] != v {
					t.Errorf("%s = %v, want %v", k, got[k], v)
				}
			}
			if got["cloudflareApiToken"] != "cf-token" || got["customDnsIp"] != "203.0.113.8" {
				t.Errorf("token or saved field wrong: %v", got)
			}

			// What was verified for one domain says nothing about another.
			if code := save(rig, `{"domain":"other.example.com","sslActive":true}`); code != http.StatusOK {
				t.Fatalf("third save = %d", code)
			}
			got = domainSettings(t, orch)
			for k := range state {
				if v, ok := got[k]; ok {
					t.Errorf("%s = %v survived a new domain", k, v)
				}
			}
			if got["domain"] != "other.example.com" || got["cloudflareApiToken"] != "cf-token" {
				t.Errorf("after a new domain: %v", got)
			}
			if code := save(rig, `{"domain":"other.example.com","cloudflareApiToken":""}`); code != http.StatusOK || domainSettings(t, orch)["cloudflareApiToken"] != "" {
				t.Errorf("an emptied token must be removed: %d %v", code, domainSettings(t, orch))
			}
		})
	}
}

// #309: the console reads ok, and takes its absence for success.
func TestVerifyDomainSaysWhetherItPassed(t *testing.T) {
	h, orch := setupTestRouter(t)
	rig := hubRig{t: t, h: h, orch: orch}
	rig.call(http.MethodPut, "/api/v1/settings/domain_settings", `{"value":{"domain":"203-0-113-7.sslip.io","sslIssuer":"R11","sslExpiresAt":"2027-01-01T00:00:00Z"}}`)
	for ip, want := range map[string]bool{"127.0.0.1": true, "203.0.113.9": false} {
		code, body := rig.call(http.MethodPost, "/api/v1/settings/domain/verify", `{"domain":"127-0-0-1.sslip.io","expectedIp":"`+ip+`"}`)
		var res map[string]any
		_ = json.Unmarshal([]byte(body), &res)
		if code != http.StatusOK || res["ok"] != want || res["dnsVerified"] != want {
			t.Errorf("expecting %s: %d %s", ip, code, body)
		}
	}
	if got := domainSettings(t, orch); got["sslIssuer"] == "R11" || got["sslExpiresAt"] == "2027-01-01T00:00:00Z" {
		t.Errorf("the certificate of the previous domain is still stored: %v", got)
	}
}

// #309: the console shows the reason of a refusal only when it comes as JSON.
func TestDomainErrorsAreJSON(t *testing.T) {
	h, _ := setupTestRouter(t)
	for _, c := range []struct{ method, path, body, want string }{
		{http.MethodPut, "/settings/domain_settings", `{"value":{"domain":"not a domain"}}`, "Invalid domain format"},
		{http.MethodPut, "/settings/domain_settings", `{`, "invalid request body"},
		{http.MethodPost, "/settings/domain/verify", `{"domain":""}`, "domain is required"},
		{http.MethodPost, "/settings/domain/verify", `{`, "invalid request body"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, "/api/v1"+c.path, strings.NewReader(c.body)))
		var res struct{ Error string }
		err := json.Unmarshal(w.Body.Bytes(), &res)
		if w.Code != http.StatusBadRequest || err != nil || !strings.HasPrefix(res.Error, c.want) || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s %s %s = %d %q %s", c.method, c.path, c.body, w.Code, w.Header().Get("Content-Type"), w.Body)
		}
	}
}
