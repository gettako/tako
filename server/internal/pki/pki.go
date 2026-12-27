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

// Authority holds the CA and the current gRPC server certificate.
type Authority struct {
	db     *sql.DB
	caCert *x509.Certificate
	caKey  *ecdsa.PrivateKey
	caPEM  []byte

	mu     sync.RWMutex
	server *tls.Certificate
}

// Load returns the persisted authority, creating the CA on first start, and makes sure
// the server certificate covers sans and is not close to expiry.
func Load(ctx context.Context, db *sql.DB, sans []string) (*Authority, error) {
	a := &Authority{db: db}
	var caPEM, caKeyEnc, srvPEM, srvKeyEnc string
	err := db.QueryRowContext(ctx, `SELECT ca_cert_pem, ca_key_enc, server_cert_pem, server_key_enc FROM pki_authority WHERE id = 1`).
		Scan(&caPEM, &caKeyEnc, &srvPEM, &srvKeyEnc)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if err := a.create(ctx); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if err := a.parseCA(caPEM, caKeyEnc); err != nil {
			return nil, err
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
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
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
		return err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	keyEnc, err := encodeKey(key)
	if err != nil {
		return err
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if _, err := a.db.ExecContext(ctx, `INSERT INTO pki_authority (id, ca_cert_pem, ca_key_enc) VALUES (1, ?, ?)`, string(caPEM), keyEnc); err != nil {
		return err
	}
	a.caCert, a.caKey, a.caPEM = cert, key, caPEM
	return nil
}

func (a *Authority) parseCA(certPEM, keyEnc string) error {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return errors.New("pki: invalid CA certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return err
	}
	keyPEM, err := security.Decrypt(keyEnc)
	if err != nil {
		return fmt.Errorf("pki: cannot decrypt CA key (wrong TAKO_ENCRYPTION_KEY?): %w", err)
	}
	kb, _ := pem.Decode([]byte(keyPEM))
	if kb == nil {
		return errors.New("pki: invalid CA key")
	}
	key, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		return err
	}
	a.caCert, a.caKey, a.caPEM = cert, key, []byte(certPEM)
	return nil
}

func encodeKey(key *ecdsa.PrivateKey) (string, error) {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", err
	}
	return security.Encrypt(string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})))
}

// Fingerprint is the hex SHA-256 of the CA certificate, embedded in install commands.
func (a *Authority) Fingerprint() string { return Fingerprint(a.caCert.Raw) }

// Fingerprint returns the hex SHA-256 of a DER certificate.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// CAPublicKey is the public key as DER SubjectPublicKeyInfo. It stays when the certificate is renewed.
func (a *Authority) CAPublicKey() []byte { return a.caCert.RawSubjectPublicKeyInfo }

// CAPEM returns the public CA certificate.
func (a *Authority) CAPEM() []byte { return a.caPEM }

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
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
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
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.caCert, &key.PublicKey, a.caKey)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	keyEnc, err := security.Encrypt(string(keyPEM))
	if err != nil {
		return err
	}
	// Serve leaf + CA so agents can pin-check the chain on first contact.
	chainPEM := append(append([]byte{}, certPEM...), a.caPEM...)
	pair, err := tls.X509KeyPair(chainPEM, keyPEM)
	if err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE pki_authority SET server_cert_pem = ?, server_key_enc = ? WHERE id = 1`, string(chainPEM), keyEnc); err != nil {
		return err
	}
	a.mu.Lock()
	a.server = &pair
	a.mu.Unlock()
	return nil
}

// ServerTLSConfig returns the gRPC server TLS config. Client certificates are verified when
// presented; callers must enforce presence per RPC (only Enroll runs without one).
func (a *Authority) ServerTLSConfig() *tls.Config {
	pool := x509.NewCertPool()
	pool.AddCert(a.caCert)
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		ClientAuth: tls.VerifyClientCertIfGiven,
		ClientCAs:  pool,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			a.mu.RLock()
			defer a.mu.RUnlock()
			return a.server, nil
		},
	}
}

// SignNode issues a client certificate for nodeID from csrPEM. Only the CSR's public key
// and signature are used; subject and SANs are ignored and the identity is server-assigned.
func (a *Authority) SignNode(csrPEM string, nodeID string) (certPEM string, serial string, notAfter time.Time, err error) {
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
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.caCert, pub, a.caKey)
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
