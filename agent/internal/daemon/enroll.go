package daemon

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gettako.dev/tako/agent/internal/client"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

const renewCheckInterval = time.Hour

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// enrollToken returns the configured token, or the one a co-located master dropped in BootstrapDir.
func (d *Daemon) enrollToken() (string, error) {
	if d.cfg.EnrollToken != "" {
		return d.cfg.EnrollToken, nil
	}
	if d.cfg.BootstrapDir == "" {
		return "", nil
	}
	b, err := os.ReadFile(filepath.Join(d.cfg.BootstrapDir, "enroll-token"))
	return strings.TrimSpace(string(b)), err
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
	token, err := d.enrollToken()
	if token == "" {
		return fmt.Errorf("no valid node certificate and no enrollment token (%v); generate a new install command in the console", err)
	}
	fp := d.cfg.CAFingerprint
	if fp == "" {
		fp = d.bootstrapFingerprint()
	}
	if fp == "" {
		fp = d.state.CAFingerprint
	}
	if fp == "" {
		return fmt.Errorf("CA fingerprint missing: pass --ca-fingerprint from the console install command")
	}
	keyPEM, csrPEM, err := client.NewKeyAndCSR(d.cfg.NodeName)
	if err != nil {
		return err
	}
	log.Printf("[tako-agent] enrolling with master %s...", d.cfg.MasterURL)
	resp, err := client.Enroll(ctx, client.Config{ServerAddr: d.cfg.MasterURL, CAFingerprint: fp}, &takov1.EnrollRequest{
		Token:     token,
		CsrPem:    csrPEM,
		Name:      d.cfg.NodeName,
		IpAddress: d.cfg.IPAddress,
		PublicIp:  d.cfg.PublicIP,
		Role:      d.cfg.Role,
	})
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
	d.grpcCli.SetCertificate(pair)
	if err := d.grpcCli.Reconnect(); err != nil {
		return err
	}
	log.Printf("[tako-agent] enrolled as node %s", resp.GetNodeId())
	return nil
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
	keyPEM, csrPEM, err := client.NewKeyAndCSR(d.state.NodeID)
	if err != nil {
		return err
	}
	rpcCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := d.grpcCli.RenewCertificate(rpcCtx, csrPEM)
	if err != nil {
		return err
	}
	pair, _, err := client.LoadKeyPair(resp.GetCertPem(), keyPEM)
	if err != nil {
		return err
	}
	d.state.CertPEM, d.state.KeyPEM = resp.GetCertPem(), keyPEM
	if err := d.saveState(); err != nil {
		return err
	}
	d.grpcCli.SetCertificate(pair)
	log.Printf("[tako-agent] node certificate renewed (expires %s)", time.Unix(resp.GetNotAfter(), 0).UTC().Format(time.RFC3339))
	return nil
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
