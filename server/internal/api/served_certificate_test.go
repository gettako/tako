package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"strings"
	"testing"
	"time"
)

// issue signs a certificate for name with parent, or with itself.
func issue(t *testing.T, name, subject string, from, until time.Time, parent *x509.Certificate, signer *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: subject}, NotBefore: from, NotAfter: until,
		IsCA: name == "", BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	if name != "" {
		template.DNSNames = []string{name}
	}
	if parent == nil {
		parent, signer = template, key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, signer)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return cert, key
}

// #421: any certificate at all counted as active, and one without an issuer as Let's Encrypt.
func TestSSLIsActiveOnlyForACertificateBrowsersAccept(t *testing.T) {
	now := time.Now().UTC()
	day := 24 * time.Hour
	root, rootKey := issue(t, "", "Test Root", now.Add(-day), now.Add(900*day), nil, nil)
	middle, middleKey := issue(t, "", "Test R11", now.Add(-day), now.Add(900*day), root, rootKey)
	leaf := func(name string, from, until time.Time) *x509.Certificate {
		c, _ := issue(t, name, "", from, until, middle, middleKey)
		return c
	}
	selfSigned, _ := issue(t, "console.example.com", "", now.Add(-day), now.Add(day), nil, nil)
	traefik, _ := issue(t, "abc.traefik.default", "TRAEFIK DEFAULT CERT", now.Add(-day), now.Add(day), nil, nil)

	previousRoots, previousServed := trustedRoots, servedCertificate
	t.Cleanup(func() { trustedRoots, servedCertificate = previousRoots, previousServed })
	trustedRoots = x509.NewCertPool()
	trustedRoots.AddCert(root)

	good := leaf("console.example.com", now.Add(-day), now.Add(60*day))
	for name, c := range map[string]struct {
		chain           []*x509.Certificate
		status, problem string
		issuer          any
	}{
		"valid":           {[]*x509.Certificate{good, middle}, "active", "", "Test R11"},
		"wildcard":        {[]*x509.Certificate{leaf("*.example.com", now.Add(-day), now.Add(day)), middle}, "active", "", "Test R11"},
		"expired":         {[]*x509.Certificate{leaf("console.example.com", now.Add(-9*day), now.Add(-day)), middle}, "error", "it expired on", "Test R11"},
		"not yet valid":   {[]*x509.Certificate{leaf("console.example.com", now.Add(day), now.Add(9*day)), middle}, "error", "not valid before", "Test R11"},
		"another name":    {[]*x509.Certificate{leaf("www.example.com", now.Add(-day), now.Add(day)), middle}, "error", "it is for www.example.com, not for console.example.com", "Test R11"},
		"self-signed":     {[]*x509.Certificate{selfSigned}, "error", "self-signed", nil},
		"missing link":    {[]*x509.Certificate{good}, "error", "not trusted", "Test R11"},
		"Traefik default": {[]*x509.Certificate{traefik}, "pending_acme", "", nil},
		"nothing served":  {nil, "pending_acme", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			rig := domainRig{newAlertRig(t)}
			rig.lookups(func() {})
			servedCertificate = func(string) []*x509.Certificate { return c.chain }
			rig.save(`{"domain":"console.example.com","customDnsIp":"203.0.113.9"}`)
			rig.check(now)
			_, s := rig.stored()
			problem, _ := s["sslProblem"].(string)
			issuer := s["sslIssuer"]
			if issuer == "" {
				issuer = nil
			}
			if s["sslStatus"] != c.status || s["sslActive"] != (c.status == "active") || issuer != c.issuer ||
				!strings.Contains(problem, c.problem) || (c.problem == "") != (problem == "") {
				t.Errorf("status %v, active %v, issuer %v, problem %q", s["sslStatus"], s["sslActive"], s["sslIssuer"], problem)
			}
		})
	}
}
