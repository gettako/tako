package traefik

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"testing"
	"time"
)

func testCertificate(t *testing.T, cn, issuerOrg string, notAfter time.Time, names ...string) *tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := &x509.Certificate{Subject: pkix.Name{CommonName: "R11"}}
	if issuerOrg != "" {
		issuer.Subject.Organization = []string{issuerOrg}
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn},
		DNSNames:     names,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
	}, issuer, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestCheckCertificates(t *testing.T) {
	expired := time.Now().Add(-24 * time.Hour).Truncate(time.Second).UTC()
	valid := time.Now().Add(60 * 24 * time.Hour)
	certs := map[string]*tls.Certificate{
		"ok.example.com":      testCertificate(t, "ok.example.com", "Let's Encrypt", valid, "ok.example.com"),
		"expired.example.com": testCertificate(t, "expired.example.com", "", expired, "expired.example.com"),
		"other.example.com":   testCertificate(t, "ok.example.com", "", valid, "ok.example.com"),
	}
	fallback := testCertificate(t, defaultCertificateCN, "", valid, "abc.traefik.default")
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if c := certs[h.ServerName]; c != nil {
			return c, nil
		}
		return fallback, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				_ = c.(*tls.Conn).Handshake()
				_ = c.Close()
			}(conn)
		}
	}()

	// The first address is closed, as tako-traefik is for an agent outside Docker.
	got := CheckCertificates(context.Background(), []string{"127.0.0.1:1", ln.Addr().String()},
		[]string{"ok.example.com", "expired.example.com", "other.example.com", "new.example.com"})
	for i, problem := range []string{"", "", "mismatch", "default"} {
		if got[i].Problem != problem || got[i].Error != "" {
			t.Errorf("%s: problem %q, error %q; want problem %q", got[i].Domain, got[i].Problem, got[i].Error, problem)
		}
	}
	if got[0].Issuer != "Let's Encrypt R11" {
		t.Errorf("issuer = %q", got[0].Issuer)
	}
	if !got[1].NotAfter.Equal(expired) {
		t.Errorf("an expired certificate must still be read: %v", got[1].NotAfter)
	}

	if got := CheckCertificates(context.Background(), []string{"127.0.0.1:1"}, []string{"ok.example.com"}); got[0].Error == "" {
		t.Error("an unreachable Traefik must be reported")
	}
}
