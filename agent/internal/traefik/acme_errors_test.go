package traefik

import (
	"strings"
	"testing"
	"time"
)

// Lines of a real Traefik 3.8.3 against Pebble, and the renewal line as its source writes it.
const acmeLog = "\x1b[90m2026-12-28T19:19:34Z\x1b[0m \x1b[31mERR\x1b[0m \x1b[1mUnable to obtain ACME certificate for domains\x1b[0m \x1b[36merror=\x1b[0m\x1b[31m\x1b[1m\"unable to generate a certificate for the domains [a.example.com]: acme: error: 400 :: urn:ietf:params:acme:error:connection :: Get \\\"http://a.example.com:80/x\\\": connection refused]\"\x1b[0m\x1b[0m \x1b[36macmeCA=\x1b[0mhttps://pebble:14000/dir \x1b[36mdomains=\x1b[0m[\"a.example.com\"] \x1b[36mrule=\x1b[0mHost(`a.example.com`)\n" +
	`{"level":"error","providerName":"letsencrypt.acme","rule":"Host(` + "`b.example.com`" + `)","error":"old","domains":["b.example.com"],"message":"Unable to obtain ACME certificate for domains"}` + "\n" +
	`{"level":"error","providerName":"letsencrypt.acme","rule":"Host(` + "`b.example.com`" + `)","error":"acme: \"new\"","domains":["b.example.com"],"message":"Unable to obtain ACME certificate for domains"}` + "\n" +
	`2026-12-28T19:19:34Z ERR Error renewing ACME certificate: {c.example.com [www.c.example.com]} error="acme: error: 429" acmeCA=https://x` + "\n" +
	`{"ClientAddr":"203.0.113.7:1","RequestPath":"/?q=Unable to obtain ACME certificate","message":""}` + "\n" +
	"2026-12-28T19:19:34Z INF Renewing ACME certificate: {d.example.com []}\n"

func TestACMEErrors(t *testing.T) {
	got := ACMEErrors(acmeLog)
	for name, want := range map[string]string{
		"a.example.com":     `Get "http://a.example.com:80/x": connection refused]`,
		"b.example.com":     `acme: "new"`,
		"c.example.com":     "acme: error: 429",
		"www.c.example.com": "acme: error: 429",
	} {
		if !strings.HasSuffix(got[name], want) || got[name] == "" {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	if len(got) != 4 {
		t.Errorf("also %v", got)
	}
}

func TestOnlyAMissingOrLateCertificateNeedsAReason(t *testing.T) {
	now, day := time.Now(), 24*time.Hour
	infos := []CertificateInfo{{Domain: "b.example.com", NotBefore: now.Add(-20 * day), NotAfter: now.Add(70 * day)}}
	read := 0
	log := func() string { read++; return acmeLog }
	AddACMEErrors(infos, log)
	if read != 0 || infos[0].Reason != "" {
		t.Errorf("read the log %d times for a good one: %+v", read, infos)
	}
	infos = append(infos,
		CertificateInfo{Domain: "A.example.com", NotBefore: now, NotAfter: now.Add(365 * day), Problem: "default"},
		CertificateInfo{Domain: "c.example.com", NotBefore: now.Add(-70 * day), NotAfter: now.Add(20 * day)},
		CertificateInfo{Domain: "e.example.com", NotBefore: now, NotAfter: now.Add(365 * day), Problem: "default"})
	AddACMEErrors(infos, log)
	if read != 1 || infos[0].Reason != "" || infos[1].Reason == "" || infos[2].Reason != "acme: error: 429" || infos[3].Reason != "" {
		t.Errorf("read %d times: %+v", read, infos)
	}
}
