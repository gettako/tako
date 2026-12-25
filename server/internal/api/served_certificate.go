package api

import (
	"cmp"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strings"
	"time"
)

// servedCertificate returns the chain a host serves, also one that a browser would reject, because
// the reason is what the operator needs. Nothing is sent over the connection.
var servedCertificate = func(host string) []*x509.Certificate {
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", net.JoinHostPort(host, "443"), &tls.Config{
		InsecureSkipVerify: true, // certificateProblem verifies
		ServerName:         host,
	})
	if err != nil {
		return nil
	}
	defer conn.Close()
	return conn.ConnectionState().PeerCertificates
}

// trustedRoots is the system's list when nil.
var trustedRoots *x509.CertPool

// isTraefikDefault recognizes what Traefik serves until a certificate is issued.
func isTraefikDefault(cert *x509.Certificate) bool {
	return cert.Subject.CommonName == "TRAEFIK DEFAULT CERT"
}

func certificateIssuer(cert *x509.Certificate) string {
	return cmp.Or(cert.Issuer.CommonName, strings.Join(cert.Issuer.Organization, ", "))
}

// certificateProblem says why a browser would reject the chain for host, or nothing.
func certificateProblem(chain []*x509.Certificate, host string, now time.Time) string {
	cert := chain[0]
	switch {
	case now.After(cert.NotAfter):
		return "it expired on " + cert.NotAfter.UTC().Format("2 January 2006")
	case now.Before(cert.NotBefore):
		return "it is not valid before " + cert.NotBefore.UTC().Format("2 January 2006")
	case cert.VerifyHostname(host) != nil:
		return "it is for " + cmp.Or(strings.Join(cert.DNSNames, ", "), cert.Subject.CommonName, "no name") + ", not for " + host
	}
	intermediates := x509.NewCertPool()
	for _, c := range chain[1:] {
		intermediates.AddCert(c)
	}
	_, err := cert.Verify(x509.VerifyOptions{DNSName: host, Intermediates: intermediates, Roots: trustedRoots, CurrentTime: now})
	if unknown := (x509.UnknownAuthorityError{}); errors.As(err, &unknown) {
		return "it is self-signed or its issuer is not trusted"
	}
	if err != nil {
		return err.Error()
	}
	return ""
}
