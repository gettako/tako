package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func TestDomainSettingsAndVerification(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := storetest.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	// 1. Test PUT with invalid domain format -> returns 400
	invalidPayload, _ := json.Marshal(map[string]any{
		"value": map[string]any{
			"domain": "invalid..domain..com",
		},
	})
	reqInvalid := httptest.NewRequest(http.MethodPut, "/api/v1/settings/domain_settings", bytes.NewReader(invalidPayload))
	reqInvalid.Header.Set("Content-Type", "application/json")
	wInvalid := httptest.NewRecorder()
	router.ServeHTTP(wInvalid, reqInvalid)
	if wInvalid.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for invalid domain, got %d: %s", wInvalid.Code, wInvalid.Body.String())
	}

	// 2. Test PUT /api/v1/settings/domain_settings with valid domain
	putPayload, _ := json.Marshal(map[string]any{
		"value": map[string]any{
			"domain":       "console.gettako.dev",
			"sslAutoRenew": true,
			"customDnsIp":  "43.156.243.241",
		},
	})
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/settings/domain_settings", bytes.NewReader(putPayload))
	reqPut.Header.Set("Content-Type", "application/json")
	wPut := httptest.NewRecorder()
	router.ServeHTTP(wPut, reqPut)
	if wPut.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PUT domain_settings, got %d: %s", wPut.Code, wPut.Body.String())
	}

	// 3. Test GET /api/v1/settings/domain_settings
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/settings/domain_settings", nil)
	wGet := httptest.NewRecorder()
	router.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET domain_settings, got %d: %s", wGet.Code, wGet.Body.String())
	}

	var dsMap map[string]any
	if err := json.Unmarshal(wGet.Body.Bytes(), &dsMap); err != nil {
		t.Fatalf("failed to parse GET domain_settings: %v", err)
	}
	if dsMap["domain"] != "console.gettako.dev" {
		t.Fatalf("expected domain console.gettako.dev, got %v", dsMap["domain"])
	}

	// 4. Test POST /api/v1/settings/domain/verify with localhost
	verifyPayload, _ := json.Marshal(map[string]any{
		"domain":     "localhost",
		"expectedIp": "127.0.0.1",
	})
	reqVerify := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(verifyPayload))
	reqVerify.Header.Set("Content-Type", "application/json")
	wVerify := httptest.NewRecorder()
	router.ServeHTTP(wVerify, reqVerify)
	if wVerify.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for verify domain, got %d: %s", wVerify.Code, wVerify.Body.String())
	}

	var vResp VerifyDomainResponse
	if err := json.Unmarshal(wVerify.Body.Bytes(), &vResp); err != nil {
		t.Fatalf("failed to parse verify response: %v", err)
	}
	if !vResp.Valid || !vResp.DnsVerified {
		t.Fatalf("expected valid and dnsVerified for localhost, got valid=%v dnsVerified=%v", vResp.Valid, vResp.DnsVerified)
	}

	// 5. Test POST /api/v1/settings/domain/verify with sslip.io domain
	sslipPayload, _ := json.Marshal(map[string]any{
		"domain":     "app-43-156-243-241.sslip.io",
		"expectedIp": "43.156.243.241",
	})
	reqSslip := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(sslipPayload))
	reqSslip.Header.Set("Content-Type", "application/json")
	wSslip := httptest.NewRecorder()
	router.ServeHTTP(wSslip, reqSslip)
	if wSslip.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for sslip.io verification, got %d: %s", wSslip.Code, wSslip.Body.String())
	}

	var sResp VerifyDomainResponse
	if err := json.Unmarshal(wSslip.Body.Bytes(), &sResp); err != nil {
		t.Fatalf("failed to parse sslip response: %v", err)
	}
	if !sResp.DnsVerified {
		t.Fatalf("expected sslip.io DNS to be verified, got %v", sResp.DnsVerified)
	}

	// 6. Verify audit log was created for domain verification
	auditReq := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	wAudit := httptest.NewRecorder()
	router.ServeHTTP(wAudit, auditReq)
	if wAudit.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for audit logs, got %d", wAudit.Code)
	}
	var logs []AuditLogResponse
	_ = json.Unmarshal(wAudit.Body.Bytes(), &logs)
	foundAudit := false
	for _, l := range logs {
		if l.Action == "verify_cluster_domain" {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected verify_cluster_domain audit log entry, found none in %d logs", len(logs))
	}
}

func TestDomainSanitizationAndEdgeCases(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := storetest.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	// 1. Verify URL with protocol and port gets sanitized and checked
	dirtyPayload, _ := json.Marshal(map[string]any{
		"domain":     "https://cluster-43-156-243-241.sslip.io:8080/dashboard",
		"expectedIp": "43.156.243.241",
	})
	reqDirty := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(dirtyPayload))
	reqDirty.Header.Set("Content-Type", "application/json")
	wDirty := httptest.NewRecorder()
	router.ServeHTTP(wDirty, reqDirty)
	if wDirty.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for sanitized domain verify, got %d: %s", wDirty.Code, wDirty.Body.String())
	}
	var dirtyResp VerifyDomainResponse
	_ = json.Unmarshal(wDirty.Body.Bytes(), &dirtyResp)
	if dirtyResp.Domain != "cluster-43-156-243-241.sslip.io" {
		t.Errorf("expected sanitized domain 'cluster-43-156-243-241.sslip.io', got '%s'", dirtyResp.Domain)
	}
	if !dirtyResp.DnsVerified {
		t.Errorf("expected DNS to be verified for sslip.io")
	}

	// 2. Empty domain should return 400
	emptyPayload, _ := json.Marshal(map[string]any{
		"domain": "",
	})
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(emptyPayload))
	reqEmpty.Header.Set("Content-Type", "application/json")
	wEmpty := httptest.NewRecorder()
	router.ServeHTTP(wEmpty, reqEmpty)
	if wEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for empty domain, got %d", wEmpty.Code)
	}

	// 3. PUT domain_settings with protocol prefix gets sanitized and accepted
	putPayload, _ := json.Marshal(map[string]any{
		"value": map[string]any{
			"domain":       "https://my-cluster.gettako.dev/",
			"sslAutoRenew": true,
		},
	})
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/settings/domain_settings", bytes.NewReader(putPayload))
	reqPut.Header.Set("Content-Type", "application/json")
	wPut := httptest.NewRecorder()
	router.ServeHTTP(wPut, reqPut)
	if wPut.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PUT domain_settings, got %d: %s", wPut.Code, wPut.Body.String())
	}

	// 4. Wildcard domain (*.gettako.dev) should be accepted and verified
	wildcardPayload, _ := json.Marshal(map[string]any{
		"domain":     "*.127-0-0-1.sslip.io",
		"expectedIp": "127.0.0.1",
	})
	reqWildcard := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(wildcardPayload))
	reqWildcard.Header.Set("Content-Type", "application/json")
	wWildcard := httptest.NewRecorder()
	router.ServeHTTP(wWildcard, reqWildcard)
	if wWildcard.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for wildcard domain, got %d: %s", wWildcard.Code, wWildcard.Body.String())
	}
	var wildResp VerifyDomainResponse
	if err := json.Unmarshal(wWildcard.Body.Bytes(), &wildResp); err != nil {
		t.Fatalf("failed to decode wildcard response: %v", err)
	}
	if !wildResp.Valid || !wildResp.DnsVerified {
		t.Fatalf("expected valid and dnsVerified for wildcard domain, got %+v", wildResp)
	}
}

func TestVerifyDomain_UsesPublicIPWithPrivateFallback(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(dbConn, bus, "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	// Mock DNS lookup deterministically
	origLookup := lookupDomainIPs
	t.Cleanup(func() { lookupDomainIPs = origLookup })
	lookupDomainIPs = func(_ context.Context, host string) ([]net.IP, error) {
		switch host {
		case "console.prod.example.com":
			return []net.IP{net.ParseIP("138.2.95.21")}, nil
		case "internal.lan.example.com":
			return []net.IP{net.ParseIP("10.0.0.140")}, nil
		default:
			return nil, nil
		}
	}

	// 1. Leader with PublicIp="138.2.95.21" and private IpAddress="10.0.0.140"
	_, err = orch.Queries().CreateNode(ctx, db.CreateNodeParams{
		ID:        "node-leader-pub",
		Name:      "tako-master",
		Role:      "leader",
		IpAddress: "10.0.0.140",
		PublicIp:  "138.2.95.21",
		Status:    "online",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	body1, _ := json.Marshal(map[string]any{"domain": "console.prod.example.com"})
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(body1))
	req1.Header.Set("Content-Type", "application/json")
	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w1.Code, w1.Body.String())
	}
	var resp1 VerifyDomainResponse
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)
	if resp1.ExpectedIP != "138.2.95.21" {
		t.Fatalf("expected ExpectedIP=138.2.95.21, got %q", resp1.ExpectedIP)
	}
	if !resp1.DnsVerified {
		t.Fatalf("expected dnsVerified=true when DNS matches leader PublicIp, got %+v", resp1)
	}

	// 2. Fallback to private IpAddress when PublicIp is empty
	_, _ = dbConn.ExecContext(ctx, "UPDATE nodes SET public_ip = '' WHERE id = 'node-leader-pub'")

	body2, _ := json.Marshal(map[string]any{"domain": "internal.lan.example.com"})
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/settings/domain/verify", bytes.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w2.Code, w2.Body.String())
	}
	var resp2 VerifyDomainResponse
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	if resp2.ExpectedIP != "10.0.0.140" {
		t.Fatalf("expected fallback ExpectedIP=10.0.0.140 when PublicIp empty, got %q", resp2.ExpectedIP)
	}
	if !resp2.DnsVerified {
		t.Fatalf("expected dnsVerified=true on private IP fallback, got %+v", resp2)
	}
}
