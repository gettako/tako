package traefik

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"strings"
	"sync"
	"time"
)

// CertificateCheckActionPrefix starts a container action that reads the certificate Traefik serves
// for each domain in the JSON array that follows.
const CertificateCheckActionPrefix = "certificate-check:"

// TLSAddrs are the places this node's Traefik answers HTTPS: its container on tako-network, or the
// host when the agent runs outside Docker.
var TLSAddrs = []string{"tako-traefik:443", "127.0.0.1:443"}

const defaultCertificateCN = "TRAEFIK DEFAULT CERT"

// CertificateInfo describes the certificate served for a domain.
type CertificateInfo struct {
	Domain    string    `json:"domain"`
	Issuer    string    `json:"issuer,omitempty"`
	NotBefore time.Time `json:"notBefore"`
	NotAfter  time.Time `json:"notAfter"`
	// Problem is "default" for Traefik's self-signed fallback, "mismatch" for a certificate issued
	// to another name, or empty.
	Problem string `json:"problem,omitempty"`
	// Reason is why Traefik could not get or renew it, in its own words.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// CheckCertificates does a TLS handshake with Traefik for each domain. It asks Traefik directly, so
// neither DNS nor a proxy in front of the node changes the answer.
func CheckCertificates(ctx context.Context, addrs, domains []string) []CertificateInfo {
	out := make([]CertificateInfo, len(domains))
	slots := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, domain := range domains {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			out[i] = checkCertificate(ctx, addrs, domain)
		}()
	}
	wg.Wait()
	return out
}

func checkCertificate(ctx context.Context, addrs []string, domain string) CertificateInfo {
	info := CertificateInfo{Domain: domain}
	var err error
	for _, addr := range addrs {
		var cert *x509.Certificate
		if cert, err = servedCertificate(ctx, addr, domain); err != nil {
			continue
		}
		info.Issuer = issuerName(cert)
		info.NotBefore, info.NotAfter = cert.NotBefore, cert.NotAfter
		if cert.Subject.CommonName == defaultCertificateCN {
			info.Problem = "default"
		} else if cert.VerifyHostname(domain) != nil {
			info.Problem = "mismatch"
		}
		return info
	}
	if err != nil {
		info.Error = "Traefik did not answer over HTTPS: " + err.Error()
	}
	return info
}

func servedCertificate(ctx context.Context, addr, domain string) (*x509.Certificate, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dialer := tls.Dialer{
		NetDialer: &net.Dialer{},
		// Reading a bad certificate is the point, so it must not fail the handshake.
		Config: &tls.Config{ServerName: domain, InsecureSkipVerify: true},
	}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return conn.(*tls.Conn).ConnectionState().PeerCertificates[0], nil
}

func issuerName(cert *x509.Certificate) string {
	name := cert.Issuer.CommonName
	if len(cert.Issuer.Organization) > 0 && !strings.HasPrefix(name, cert.Issuer.Organization[0]) {
		name = strings.TrimSpace(cert.Issuer.Organization[0] + " " + name)
	}
	return name
}
