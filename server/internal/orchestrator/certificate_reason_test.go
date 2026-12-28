package orchestrator

import (
	"testing"
	"time"
)

func TestExplainACME(t *testing.T) {
	for details, want := range map[string]string{
		"": "",
		`acme: error: 400 :: urn:ietf:params:acme:error:connection :: Get "http://a.example.com": connection refused`:                                          "Let's Encrypt could not reach port 80 of the domain. Its DNS points elsewhere, or a firewall is in the way",
		"acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for a.example.com":                                           "The domain has no DNS record that points to this node",
		"acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: 203.0.113.7: Invalid response from http://a.example.com/.well-known/x: 404":            "Another server answered for the domain. Its DNS points elsewhere, or a proxy is in front of this node",
		"acme: error: 429 :: urn:ietf:params:acme:error:rateLimited :: too many failed authorizations (5) for \"a.example.com\", retry after 2026-12-29 10:00": "Let's Encrypt refuses more tries for now. Only waiting helps: trying again does not",
		"acme: error: 403 :: urn:ietf:params:acme:error:caa :: CAA record for a.example.com prevents issuance":                                                 "A CAA record in the DNS of the domain does not allow Let's Encrypt",
		"something new": "Let's Encrypt did not give a certificate",
	} {
		if got := explainACME(details); got != want {
			t.Errorf("%q: %q, want %q", details, got, want)
		}
	}
}

func TestAReasonGoesWithItsCertificate(t *testing.T) {
	now := time.Now()
	row := certificateRow{notBefore: now.Add(-time.Hour).Format(time.RFC3339), notAfter: now.Add(89 * 24 * time.Hour).Format(time.RFC3339), reason: "x"}
	if c := row.certificate(now); c.Reason != "" || c.Details != "" {
		t.Errorf("a good certificate has %+v", c)
	}
	row.problem = "default"
	if c := row.certificate(now); c.Reason == "" || c.Details != "x" {
		t.Errorf("a missing one has %+v", c)
	}
}
