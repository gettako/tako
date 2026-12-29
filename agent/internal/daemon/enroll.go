package daemon

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gettako.dev/tako/agent/internal/client"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

const renewCheckInterval = time.Hour

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// defaultBootstrapDir is where a co-located master drops its bootstrap files. The Traefik dynamic
// directory is shared with the master in every install layout, including pre-mTLS ones whose
// compose file knows nothing about a bootstrap volume.
func defaultBootstrapDir() string {
	dir := os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR")
	if dir == "" {
		dir = "/etc/tako/traefik/dynamic"
	}
	boot := filepath.Join(dir, ".tako-bootstrap")
	if st, err := os.Stat(boot); err == nil && st.IsDir() {
		return boot
	}
	return ""
}

// enrollTokens lists candidate tokens in priority order: the configured one, then the one a
// co-located master dropped in BootstrapDir. An upgraded install may still carry a stale configured
// token, so callers fall through to the next candidate when one is refused.
func (d *Daemon) enrollTokens() []string {
	var out []string
	if d.cfg.EnrollToken != "" {
		out = append(out, d.cfg.EnrollToken)
	}
	if d.cfg.BootstrapDir != "" {
		if b, err := os.ReadFile(filepath.Join(d.cfg.BootstrapDir, "enroll-token")); err == nil {
			if t := strings.TrimSpace(string(b)); t != "" && t != d.cfg.EnrollToken {
				out = append(out, t)
			}
		}
	}
	return out
}

// hasUnspentToken reports whether a candidate token differs from the one the stored certificate came from.
func (d *Daemon) hasUnspentToken() bool {
	for _, t := range d.enrollTokens() {
		if hashToken(t) != d.state.EnrolledWith {
			return true
		}
	}
	return false
}

// bootstrapFingerprint derives the CA fingerprint from the CA certificate shared by a co-located master.
func (d *Daemon) bootstrapFingerprint() string {
	if d.cfg.BootstrapDir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(d.cfg.BootstrapDir, "ca.crt"))
	if err != nil {
		return ""
	}
	_, leaf, err := client.LoadCertOnly(b)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(leaf.Raw)
	return hex.EncodeToString(sum[:])
}

// certUsable reports whether the stored certificate parses and has not expired.
func (d *Daemon) certUsable() bool {
	if d.state.CertPEM == "" || d.state.KeyPEM == "" {
		return false
	}
	_, leaf, err := client.LoadKeyPair(d.state.CertPEM, d.state.KeyPEM)
	return err == nil && time.Now().Before(leaf.NotAfter)
}

// ensureCertificate enrolls with a one-time token when there is no usable certificate.
// The caller must hold d.mu or otherwise have exclusive access to state.
func (d *Daemon) ensureCertificate(ctx context.Context) error {
	if d.certUsable() {
		return nil
	}
	tokens := d.enrollTokens()
	if len(tokens) == 0 {
		return fmt.Errorf("no valid node certificate and no enrollment token; generate a new install command in the console")
	}
	fp, _ := d.connectionPins()
	if fp == "" {
		fp = d.bootstrapFingerprint()
	}
	if fp == "" {
		return fmt.Errorf("CA fingerprint missing: pass --ca-fingerprint from the console install command")
	}
	keyPEM, csrPEM, err := client.NewKeyAndCSR(d.cfg.NodeName)
	if err != nil {
		return err
	}
	log.Printf("[tako-agent] enrolling with master %s...", d.cfg.MasterURL)
	var (
		resp  *takov1.CertificateResponse
		token string
	)
	for _, token = range tokens {
		resp, err = client.Enroll(ctx, client.Config{ServerAddr: d.cfg.MasterURL, CAFingerprint: fp}, &takov1.EnrollRequest{
			Token:     token,
			CsrPem:    csrPEM,
			Name:      d.cfg.NodeName,
			IpAddress: d.cfg.IPAddress,
			PublicIp:  d.cfg.PublicIP,
			Role:      d.cfg.Role,
		})
		if status.Code(err) != codes.PermissionDenied {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("enrollment failed: %w", err)
	}
	pair, _, err := client.LoadKeyPair(resp.GetCertPem(), keyPEM)
	if err != nil {
		return fmt.Errorf("master returned an unusable certificate: %w", err)
	}
	d.state = State{
		NodeID:        resp.GetNodeId(),
		CertPEM:       resp.GetCertPem(),
		KeyPEM:        keyPEM,
		CAFingerprint: client.NormalizeFingerprint(fp),
		EnrolledWith:  hashToken(token),
	}
	if err := d.saveState(); err != nil {
		return fmt.Errorf("failed to persist node certificate: %w", err)
	}
	if err := d.grpcCli.InstallIdentity(pair, d.state.CAFingerprint, ""); err != nil {
		return err
	}
	log.Printf("[tako-agent] enrolled as node %s", resp.GetNodeId())
	return nil
}

func (d *Daemon) connectionPins() (active, next string) {
	configured := client.NormalizeFingerprint(d.cfg.CAFingerprint)
	if configured != "" && configured != d.state.InitialCAFingerprint && configured != d.state.CAFingerprint {
		return configured, ""
	}
	return d.state.CAFingerprint, d.state.NextCAFingerprint
}

// renewDue is true once 2/3 of the certificate lifetime has passed, leaving a wide margin for outages and skew.
func renewDue(leaf *x509.Certificate, now time.Time) bool {
	life := leaf.NotAfter.Sub(leaf.NotBefore)
	return !now.Before(leaf.NotBefore.Add(life * 2 / 3))
}

// renewIfDue replaces the node certificate over the existing mTLS connection.
func (d *Daemon) renewIfDue(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.certUsable() {
		return nil
	}
	_, leaf, _ := client.LoadKeyPair(d.state.CertPEM, d.state.KeyPEM)
	if !renewDue(leaf, time.Now()) {
		return nil
	}
	return d.renewCertificate(ctx, d.state.NextCAFingerprint)
}

func (d *Daemon) renewCertificate(ctx context.Context, next string) error {
	keyPEM, csrPEM, err := client.NewKeyAndCSR(d.state.NodeID)
	if err != nil {
		return err
	}
	rpcCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := d.grpcCli.RenewCertificate(rpcCtx, csrPEM, next)
	if err != nil {
		return err
	}
	pair, leaf, err := client.LoadKeyPair(resp.GetCertPem(), keyPEM)
	if err != nil {
		return err
	}
	if next != "" {
		block, _ := pem.Decode([]byte(resp.GetCaPem()))
		if block == nil {
			return fmt.Errorf("the master returned no staged CA certificate")
		}
		root, err := x509.ParseCertificate(block.Bytes)
		if err != nil || client.NormalizeFingerprint(next) != caFingerprint(block.Bytes) || leaf.CheckSignatureFrom(root) != nil {
			return fmt.Errorf("the new certificate does not match the staged CA")
		}
	}
	state := d.state
	state.CertPEM, state.KeyPEM, state.NextCAFingerprint = resp.GetCertPem(), keyPEM, next
	if next != "" && state.InitialCAFingerprint == "" {
		state.InitialCAFingerprint = state.CAFingerprint
	}
	if err := d.saveRotatedIdentity(state, pair); err != nil {
		return err
	}
	log.Printf("[tako-agent] node certificate renewed (expires %s)", time.Unix(resp.GetNotAfter(), 0).UTC().Format(time.RFC3339))
	return nil
}

func caFingerprint(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (d *Daemon) saveRotatedIdentity(state State, pair tls.Certificate) error {
	previous := d.state
	d.state = state
	if err := d.saveState(); err != nil {
		d.state = previous
		return err
	}
	if state.CAFingerprint == previous.CAFingerprint && state.NextCAFingerprint == "" && previous.NextCAFingerprint == "" {
		d.grpcCli.SetCertificate(pair)
		return nil
	}
	return d.grpcCli.InstallIdentity(pair, state.CAFingerprint, state.NextCAFingerprint)
}

func (d *Daemon) syncCARotation(ctx context.Context, resp *takov1.HeartbeatResponse, master peer.Peer) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := resp.GetNextCaFingerprint()
	if next != "" && next != d.state.NextCAFingerprint {
		if d.cfg.StateFile == "" {
			return fmt.Errorf("the agent needs a state file to rotate its CA")
		}
		return d.renewCertificate(ctx, next)
	}
	if d.state.NextCAFingerprint == "" || resp.GetCurrentCaFingerprint() != d.state.NextCAFingerprint {
		return nil
	}
	tlsInfo, ok := master.AuthInfo.(credentials.TLSInfo)
	if !ok || len(tlsInfo.State.PeerCertificates) < 2 {
		return fmt.Errorf("master did not present its certificate chain")
	}
	chain := tlsInfo.State.PeerCertificates
	if caFingerprint(chain[len(chain)-1].Raw) != d.state.NextCAFingerprint {
		return d.grpcCli.Reconnect()
	}
	pair, _, err := client.LoadKeyPair(d.state.CertPEM, d.state.KeyPEM)
	if err != nil {
		return err
	}
	state := d.state
	state.CAFingerprint, state.NextCAFingerprint = state.NextCAFingerprint, ""
	return d.saveRotatedIdentity(state, pair)
}

func (d *Daemon) renewLoop(ctx context.Context) {
	ticker := time.NewTicker(renewCheckInterval)
	defer ticker.Stop()
	for {
		if err := d.renewIfDue(ctx); err != nil {
			log.Printf("[tako-agent] warning: certificate renewal failed, will retry: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
