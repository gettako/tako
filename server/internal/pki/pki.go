// Package pki implements the master's internal certificate authority for agent mTLS:
// CA and server certificate lifecycle, and CSR signing with server-assigned node identity.
package pki

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/security"
)

const (
	CALifetime         = 10 * 365 * 24 * time.Hour
	ServerCertLifetime = 365 * 24 * time.Hour
	NodeCertLifetime   = 90 * 24 * time.Hour
	// Backdating NotBefore keeps nodes with a slightly slow clock from being rejected.
	clockSkewBackdate = 5 * time.Minute

	nodeURIScheme = "spiffe"
	nodeURIHost   = "tako"
	nodeURIPrefix = "/node/"
)

type issuer struct {
	caCert *x509.Certificate
	caKey  *ecdsa.PrivateKey
	caPEM  []byte
}

// Authority holds the CA and the current gRPC server certificate.
type Authority struct {
	db       *sql.DB
	mu       sync.RWMutex
	active   *issuer
	next     *issuer
	original *x509.Certificate
	server   *tls.Certificate
}

// Load returns the persisted authority, creating the CA on first start, and makes sure
// the server certificate covers sans and is not close to expiry.
func Load(ctx context.Context, db *sql.DB, sans []string) (*Authority, error) {
	a := &Authority{db: db}
	var caPEM, caKeyEnc, srvPEM, srvKeyEnc, nextPEM, nextKeyEnc, originalPEM string
	err := db.QueryRowContext(ctx, `SELECT ca_cert_pem, ca_key_enc, server_cert_pem, server_key_enc,
		next_ca_cert_pem, next_ca_key_enc, original_ca_cert_pem FROM pki_authority WHERE id = 1`).
		Scan(&caPEM, &caKeyEnc, &srvPEM, &srvKeyEnc, &nextPEM, &nextKeyEnc, &originalPEM)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if err := a.create(ctx); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		a.active, err = parseIssuer(caPEM, caKeyEnc)
		if err != nil {
			return nil, err
		}
		if nextPEM != "" || nextKeyEnc != "" {
			a.next, err = parseIssuer(nextPEM, nextKeyEnc)
			if err != nil {
				return nil, fmt.Errorf("pki: cannot load staged authority: %w", err)
			}
		}
		if originalPEM != "" {
			a.original, err = parseRootCert(originalPEM)
			if err != nil {
				return nil, fmt.Errorf("pki: cannot load original CA certificate: %w", err)
			}
		}
		if srvPEM != "" && srvKeyEnc != "" {
			if keyPEM, err := security.Decrypt(srvKeyEnc); err == nil {
				if c, err := tls.X509KeyPair([]byte(srvPEM), []byte(keyPEM)); err == nil {
					a.server = &c
				}
			}
		}
	}
	if !a.serverCertCovers(sans) {
		if err := a.RegenerateServerCert(ctx, sans); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (a *Authority) create(ctx context.Context) error {
	root, keyEnc, err := generateIssuer()
	if err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, `INSERT INTO pki_authority (id, ca_cert_pem, ca_key_enc) VALUES (1, ?, ?)`, string(root.caPEM), keyEnc); err != nil {
		return err
	}
	a.active = root
	return nil
}

func generateIssuer() (*issuer, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          newSerial(),
		Subject:               pkix.Name{CommonName: "Tako Internal CA"},
		NotBefore:             now.Add(-clockSkewBackdate),
		NotAfter:              now.Add(CALifetime),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, "", err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, "", err
	}
	keyEnc, err := encodeKey(key)
	if err != nil {
		return nil, "", err
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return &issuer{cert, key, caPEM}, keyEnc, nil
}

func parseRootCert(certPEM string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return nil, errors.New("pki: invalid CA certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

func parseIssuer(certPEM, keyEnc string) (*issuer, error) {
	cert, err := parseRootCert(certPEM)
	if err != nil {
		return nil, err
	}
	keyPEM, err := security.Decrypt(keyEnc)
	if err != nil {
		return nil, fmt.Errorf("pki: cannot decrypt CA key (wrong TAKO_ENCRYPTION_KEY?): %w", err)
	}
	kb, _ := pem.Decode([]byte(keyPEM))
	if kb == nil {
		return nil, errors.New("pki: invalid CA key")
	}
	key, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		return nil, err
	}
	return &issuer{cert, key, []byte(certPEM)}, nil
}

func encodeKey(key *ecdsa.PrivateKey) (string, error) {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", err
	}
	return security.Encrypt(string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})))
}

// Fingerprint is the hex SHA-256 of the CA certificate, embedded in install commands.
func (a *Authority) Fingerprint() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return Fingerprint(a.active.caCert.Raw)
}

// Fingerprint returns the hex SHA-256 of a DER certificate.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// InstallationPublicKey identifies this installation independently of its current CA.
func (a *Authority) InstallationPublicKey() []byte {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.original != nil {
		return a.original.RawSubjectPublicKeyInfo
	}
	return a.active.caCert.RawSubjectPublicKeyInfo
}

// CAPEM returns the public CA certificate.
func (a *Authority) CAPEM() []byte {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.active.caPEM
}

func (a *Authority) serverCertCovers(sans []string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.server == nil || len(a.server.Certificate) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(a.server.Certificate[0])
	if err != nil || time.Until(leaf.NotAfter) < ServerCertLifetime/3 {
		return false
	}
	for _, s := range sans {
		if ip := net.ParseIP(s); ip != nil {
			if leaf.VerifyHostname(ip.String()) != nil {
				return false
			}
		} else if leaf.VerifyHostname(s) != nil {
			return false
		}
	}
	return true
}

// RegenerateServerCert issues a fresh server certificate for sans and swaps it in without restart.
func (a *Authority) RegenerateServerCert(ctx context.Context, sans []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	pair, chainPEM, keyEnc, err := a.active.serverCertificate(sans)
	if err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE pki_authority SET server_cert_pem = ?, server_key_enc = ? WHERE id = 1`, chainPEM, keyEnc); err != nil {
		return err
	}
	a.server = pair
	return nil
}

func (root *issuer) serverCertificate(sans []string) (*tls.Certificate, string, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", "", err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: newSerial(),
		Subject:      pkix.Name{CommonName: "tako-server"},
		NotBefore:    now.Add(-clockSkewBackdate),
		NotAfter:     now.Add(ServerCertLifetime),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, s := range sans {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if ip := net.ParseIP(s); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, s)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, root.caCert, &key.PublicKey, root.caKey)
	if err != nil {
		return nil, "", "", err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, "", "", err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	keyEnc, err := security.Encrypt(string(keyPEM))
	if err != nil {
		return nil, "", "", err
	}
	// Serve leaf + CA so agents can pin-check the chain on first contact.
	chainPEM := append(certPEM, root.caPEM...)
	pair, err := tls.X509KeyPair(chainPEM, keyPEM)
	if err != nil {
		return nil, "", "", err
	}
	return &pair, string(chainPEM), keyEnc, nil
}

// ServerTLSConfig returns the gRPC server TLS config. Client certificates are verified when
// presented; callers must enforce presence per RPC (only Enroll runs without one).
func (a *Authority) ServerTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			a.mu.RLock()
			defer a.mu.RUnlock()
			pool := x509.NewCertPool()
			pool.AddCert(a.active.caCert)
			if a.next != nil {
				pool.AddCert(a.next.caCert)
			}
			return &tls.Config{
				MinVersion:             tls.VersionTLS13,
				NextProtos:             []string{"h2"},
				ClientAuth:             tls.VerifyClientCertIfGiven,
				ClientCAs:              pool,
				Certificates:           []tls.Certificate{*a.server},
				SessionTicketsDisabled: true,
			}, nil
		},
	}
}

// SignNode issues a client certificate for nodeID from csrPEM. Only the CSR's public key
// and signature are used; subject and SANs are ignored and the identity is server-assigned.
func (a *Authority) SignNode(csrPEM string, nodeID string) (certPEM string, serial string, notAfter time.Time, err error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.active.signNode(csrPEM, nodeID)
}

func (root *issuer) signNode(csrPEM string, nodeID string) (certPEM string, serial string, notAfter time.Time, err error) {
	block, _ := pem.Decode([]byte(csrPEM))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return "", "", time.Time{}, errors.New("invalid CSR")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return "", "", time.Time{}, errors.New("invalid CSR")
	}
	if err := csr.CheckSignature(); err != nil {
		return "", "", time.Time{}, errors.New("invalid CSR signature")
	}
	pub, ok := csr.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return "", "", time.Time{}, errors.New("CSR must use an ECDSA P-256 key")
	}
	now := time.Now()
	sn := newSerial()
	tmpl := &x509.Certificate{
		SerialNumber: sn,
		Subject:      pkix.Name{CommonName: nodeID},
		URIs:         []*url.URL{NodeURI(nodeID)},
		NotBefore:    now.Add(-clockSkewBackdate),
		NotAfter:     now.Add(NodeCertLifetime),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, root.caCert, pub, root.caKey)
	if err != nil {
		return "", "", time.Time{}, err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), sn.Text(16), tmpl.NotAfter, nil
}

// NodeURI is the URI SAN carrying a node's identity.
func NodeURI(nodeID string) *url.URL {
	return &url.URL{Scheme: nodeURIScheme, Host: nodeURIHost, Path: nodeURIPrefix + nodeID}
}

// NodeIdentity extracts the server-assigned node ID and serial from a verified client certificate.
func NodeIdentity(cert *x509.Certificate) (nodeID, serial string, ok bool) {
	for _, u := range cert.URIs {
		if u.Scheme == nodeURIScheme && u.Host == nodeURIHost && strings.HasPrefix(u.Path, nodeURIPrefix) {
			if id := strings.TrimPrefix(u.Path, nodeURIPrefix); id != "" {
				return id, cert.SerialNumber.Text(16), true
			}
		}
	}
	return "", "", false
}

func newSerial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		panic(err)
	}
	return n.Add(n, big.NewInt(1))
}
