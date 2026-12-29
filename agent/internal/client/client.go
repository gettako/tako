// Package client provides the gRPC client used by the agent daemon to communicate
// with the master server over mutual TLS pinned to the master's CA fingerprint.
package client

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
)

// Config configures the master connection.
type Config struct {
	ServerAddr string
	// CAFingerprint is the hex SHA-256 of the master CA certificate, from the install command.
	CAFingerprint     string
	NextCAFingerprint string
}

// Client wraps a gRPC ClientConn and provides typed RPC wrappers.
type Client struct {
	mu          sync.RWMutex
	cfg         Config
	cert        *tls.Certificate
	conn        *grpc.ClientConn
	agentClient takov1.AgentServiceClient
}

// NormalizeFingerprint lowercases and strips separators so "AB:CD" and "abcd" compare equal.
func NormalizeFingerprint(fp string) string {
	return strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(fp))
}

// pinnedTLS trusts the master only if the CA at the end of its chain matches fingerprint and
// signed a ServerAuth leaf. Hostname is not checked, so the master's IP/domain can change.
func (c *Client) pinnedTLS(fingerprint, next string) *tls.Config {
	want, staged := NormalizeFingerprint(fingerprint), NormalizeFingerprint(next)
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // replaced by VerifyPeerCertificate below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			return verifyPinned(raw, want, staged)
		},
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			c.mu.RLock()
			defer c.mu.RUnlock()
			if c.cert == nil {
				return &tls.Certificate{}, nil
			}
			return c.cert, nil
		},
	}
}

func verifyPinned(raw [][]byte, fingerprints ...string) error {
	if len(raw) < 2 {
		return errors.New("master did not present a CA chain or no CA fingerprint configured")
	}
	certs := make([]*x509.Certificate, len(raw))
	for i, der := range raw {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return err
		}
		certs[i] = cert
	}
	ca := certs[len(certs)-1]
	sum := sha256.Sum256(ca.Raw)
	matches := 0
	for _, fingerprint := range fingerprints {
		matches |= subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(fingerprint))
	}
	if matches != 1 {
		return errors.New("master CA fingerprint does not match the pinned fingerprint")
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	leaf := certs[0]
	// A slow local clock must not lock the node out: never evaluate before the leaf became valid.
	now := time.Now()
	if now.Before(leaf.NotBefore) {
		now = leaf.NotBefore.Add(time.Second)
	}
	_, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	return err
}

func dial(addr string, creds credentials.TransportCredentials) (*grpc.ClientConn, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(creds),
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff: backoff.Config{
				BaseDelay:  100 * time.Millisecond,
				Multiplier: 1.6,
				Jitter:     0.2,
				MaxDelay:   5 * time.Second,
			},
			MinConnectTimeout: 5 * time.Second,
		}),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                30 * time.Second,
			Timeout:             5 * time.Second,
			PermitWithoutStream: true,
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to dial master %s: %w", addr, err)
	}
	return conn, nil
}

// New creates a lazily connected client. Install a node certificate with SetCertificate
// before the first RPC other than Enroll.
func New(cfg Config) (*Client, error) {
	c := &Client{cfg: cfg}
	conn, err := dial(cfg.ServerAddr, credentials.NewTLS(c.pinnedTLS(cfg.CAFingerprint, cfg.NextCAFingerprint)))
	if err != nil {
		return nil, err
	}
	c.conn = conn
	c.agentClient = takov1.NewAgentServiceClient(conn)
	return c, nil
}

// Reconnect replaces the connection so the next handshake presents the current certificate.
// Streams on the old connection end and callers re-fetch AgentClient.
func (c *Client) Reconnect() error {
	c.mu.Lock()
	old, err := c.replaceConnection()
	c.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return err
}

// InstallIdentity applies the persisted certificate and pins to a new connection.
func (c *Client) InstallIdentity(cert tls.Certificate, current, next string) error {
	c.mu.Lock()
	oldCert, oldPins := c.cert, c.cfg
	c.cert, c.cfg.CAFingerprint, c.cfg.NextCAFingerprint = &cert, current, next
	old, err := c.replaceConnection()
	if err != nil {
		c.cert, c.cfg = oldCert, oldPins
	}
	c.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return err
}

func (c *Client) replaceConnection() (*grpc.ClientConn, error) {
	conn, err := dial(c.cfg.ServerAddr, credentials.NewTLS(c.pinnedTLS(c.cfg.CAFingerprint, c.cfg.NextCAFingerprint)))
	if err != nil {
		return nil, err
	}
	old := c.conn
	c.conn = conn
	c.agentClient = takov1.NewAgentServiceClient(conn)
	return old, nil
}

func (c *Client) stub() takov1.AgentServiceClient {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.agentClient
}

// SetCertificate swaps the client certificate used for new TLS handshakes (enrollment, renewal).
func (c *Client) SetCertificate(cert tls.Certificate) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cert = &cert
}

// Enroll exchanges an enrollment token and CSR for a node certificate. It uses its own
// short-lived certificate-less connection so the main connection never caches a handshake without one.
func Enroll(ctx context.Context, cfg Config, req *takov1.EnrollRequest) (*takov1.CertificateResponse, error) {
	tmp := &Client{cfg: cfg}
	conn, err := dial(cfg.ServerAddr, credentials.NewTLS(tmp.pinnedTLS(cfg.CAFingerprint, "")))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return takov1.NewAgentServiceClient(conn).Enroll(ctx, req)
}

// RenewCertificate requests a replacement certificate over the current mTLS connection.
func (c *Client) RenewCertificate(ctx context.Context, csrPEM, nextCA string) (*takov1.CertificateResponse, error) {
	return c.stub().RenewCertificate(ctx, &takov1.RenewCertificateRequest{CsrPem: csrPEM, NextCaFingerprint: nextCA})
}

// RegisterNode invokes the RegisterNode RPC to enroll or re-identify the agent with the master server.
func (c *Client) RegisterNode(ctx context.Context, req *takov1.RegisterNodeRequest) (*takov1.RegisterNodeResponse, error) {
	return c.stub().RegisterNode(ctx, req)
}

// Heartbeat transmits host and container resource metrics to the master server.
func (c *Client) Heartbeat(ctx context.Context, req *takov1.HeartbeatRequest, opts ...grpc.CallOption) (*takov1.HeartbeatResponse, error) {
	return c.stub().Heartbeat(ctx, req, opts...)
}

// AgentClient returns the underlying gRPC generated client stub for streaming tasks.
func (c *Client) AgentClient() takov1.AgentServiceClient {
	return c.stub()
}

// Close closes the underlying gRPC client transport connection.
func (c *Client) Close() error {
	c.mu.RLock()
	conn := c.conn
	c.mu.RUnlock()
	if conn != nil {
		return conn.Close()
	}
	return nil
}
