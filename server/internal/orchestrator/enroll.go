package orchestrator

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/pki"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	enrollTokenTimeFormat = "2006-01-02 15:04:05.000000000"
	// EnrollTokenTTL is deliberately short: the console issues a token right before the install command runs.
	EnrollTokenTTL = time.Hour
)

// SetPKI attaches the certificate authority used for enrollment and renewal.
func (o *Orchestrator) SetPKI(a *pki.Authority) { o.pki = a }

// PKI returns the attached certificate authority, or nil.
func (o *Orchestrator) PKI() *pki.Authority { return o.pki }

func hashEnrollToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// IssueEnrollToken generates a random single-use enrollment token, persists only its SHA-256
// hash, and returns the plaintext. A non-empty nodeID binds the token to that node (re-enroll
// of an existing node, or the master's own agent).
func (o *Orchestrator) IssueEnrollToken(ctx context.Context, ttl time.Duration, nodeID string) (string, error) {
	if ttl <= 0 {
		ttl = EnrollTokenTTL
	}
	token := randomHex(24)
	expiresAt := time.Now().UTC().Add(ttl).Format(enrollTokenTimeFormat)
	if _, err := o.db.ExecContext(ctx,
		`INSERT INTO enrollment_tokens (token_hash, expires_at, node_id) VALUES (?, ?, ?)`,
		hashEnrollToken(token), expiresAt, nodeID,
	); err != nil {
		return "", fmt.Errorf("failed to persist enrollment token: %w", err)
	}
	return token, nil
}

// consumeEnrollToken atomically spends a valid token and returns the node it is bound to ("" if unbound).
func (o *Orchestrator) consumeEnrollToken(ctx context.Context, token string) (boundNodeID string, err error) {
	if token == "" {
		return "", errInvalidToken
	}
	hash := hashEnrollToken(token)
	var stored string
	err = o.db.QueryRowContext(ctx, `SELECT token_hash FROM enrollment_tokens WHERE token_hash = ?`, hash).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && subtle.ConstantTimeCompare([]byte(stored), []byte(hash)) != 1) {
		return "", errInvalidToken
	}
	if err != nil {
		return "", err
	}
	now := time.Now().UTC().Format(enrollTokenTimeFormat)
	err = o.db.QueryRowContext(ctx,
		`UPDATE enrollment_tokens SET used_at = ? WHERE token_hash = ? AND used_at IS NULL AND expires_at > ? RETURNING node_id`,
		now, hash, now,
	).Scan(&boundNodeID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errInvalidToken
	}
	return boundNodeID, err
}

var errInvalidToken = errors.New("invalid enrollment token")

var nonIDChars = regexp.MustCompile(`[^a-z0-9._-]+`)

func sanitizeNodeID(name string) string {
	id := strings.Trim(nonIDChars.ReplaceAllString(strings.ToLower(name), "-"), "-.")
	if id == "" {
		id = "node"
	}
	if len(id) > 48 {
		id = id[:48]
	}
	return id
}

// EnrollNode trades a one-time token and CSR for a node certificate. The node ID is chosen by
// the server (or taken from the token binding); nothing in the CSR or request can pick another node's identity.
func (o *Orchestrator) EnrollNode(ctx context.Context, req *takov1.EnrollRequest) (*takov1.CertificateResponse, error) {
	o.caRotationMu.Lock()
	defer o.caRotationMu.Unlock()
	if o.pki == nil {
		return nil, status.Error(codes.Unavailable, "certificate authority not ready")
	}
	// Peek first so a malformed CSR doesn't burn a token, then spend the token before issuing.
	if _, _, _, err := o.pki.SignNode(req.GetCsrPem(), "csr-check"); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	bound, err := o.consumeEnrollToken(ctx, req.GetToken())
	if err != nil {
		if errors.Is(err, errInvalidToken) {
			return nil, status.Error(codes.PermissionDenied, "invalid enrollment token")
		}
		return nil, status.Error(codes.Internal, "failed to verify enrollment token")
	}

	masterID := o.MasterNodeID()
	nodeID := bound
	role := req.GetRole()
	if nodeID == "" {
		if role != "" && role != "worker" {
			return nil, status.Error(codes.PermissionDenied, "a new node can only be a worker")
		}
		nodeID = sanitizeNodeID(req.GetName())
		if _, err := o.queries.GetNodeByID(ctx, nodeID); err == nil || nodeID == masterID {
			nodeID += "-" + randomHex(3)
		}
	}
	existing, err := o.queries.GetNodeByID(ctx, nodeID)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, status.Errorf(codes.Internal, "database error: %v", err)
	}
	if bound != "" && !exists && bound != masterID {
		return nil, status.Error(codes.NotFound, "node bound to token no longer exists")
	}
	if nodeID == masterID {
		role = "leader"
	} else if role == "" {
		role = "worker"
	}

	certPEM, serial, notAfter, err := o.pki.SignNode(req.GetCsrPem(), nodeID)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to issue certificate")
	}
	if exists {
		tx, txErr := o.db.BeginTx(ctx, nil)
		if txErr != nil {
			return nil, status.Error(codes.Internal, "failed to start enrollment transaction")
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, `DELETE FROM pki_rotation_nodes WHERE node_id = ?`, existing.ID); err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE nodes SET cert_serial = ?, cert_previous = '', status = 'online', last_heartbeat = CURRENT_TIMESTAMP WHERE id = ?`, serial, existing.ID)
		}
		if err == nil {
			err = tx.Commit()
		}
	} else {
		if _, err = o.queries.CreateNode(ctx, nodeParams(nodeID, role, req)); err == nil {
			_, err = o.db.ExecContext(ctx, `UPDATE nodes SET cert_serial = ?, hostname = CASE WHEN ? <> id THEN ? ELSE '' END, last_heartbeat = CURRENT_TIMESTAMP WHERE id = ?`, serial, req.GetName(), req.GetName(), nodeID)
		}
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to record node: %v", err)
	}
	o.publishNodeOnline(nodeID, req.GetName())
	return &takov1.CertificateResponse{NodeId: nodeID, CertPem: certPEM, CaPem: string(o.pki.CAPEM()), NotAfter: notAfter.Unix()}, nil
}

// RenewNodeCertificate issues a replacement certificate for an already authenticated node.
// The previous certificate stays accepted until the new one is first seen, since the agent may never
// get the answer or fail to store it. A previous one that is still set means the current was never seen.
func (o *Orchestrator) RenewNodeCertificate(ctx context.Context, nodeID, csrPEM, targetCA string) (*takov1.CertificateResponse, error) {
	o.caRotationMu.Lock()
	defer o.caRotationMu.Unlock()
	if o.pki == nil {
		return nil, status.Error(codes.Unavailable, "certificate authority not ready")
	}
	var certPEM, serial, caPEM string
	var expires int64
	var err error
	if targetCA == "" {
		var notAfter time.Time
		certPEM, serial, notAfter, err = o.pki.SignNode(csrPEM, nodeID)
		expires = notAfter.Unix()
		caPEM = string(o.pki.CAPEM())
	} else {
		certPEM, serial, caPEM, expires, err = o.pki.SignStagedNode(csrPEM, nodeID, targetCA)
	}
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to start certificate renewal")
	}
	defer tx.Rollback()
	if targetCA != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO pki_rotation_nodes (node_id, serial) VALUES (?, ?)
			ON CONFLICT(node_id) DO UPDATE SET serial = excluded.serial, verified = 0,
			previous_serial = CASE WHEN pki_rotation_nodes.verified = 1 THEN pki_rotation_nodes.serial ELSE pki_rotation_nodes.previous_serial END`, nodeID, serial)
	} else {
		var staged bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pki_rotation_nodes WHERE node_id = ?)`, nodeID).Scan(&staged)
		if err == nil && staged {
			return nil, status.Error(codes.FailedPrecondition, "renew with the staged certificate authority")
		}
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to record certificate issuer")
	}
	res, err := tx.ExecContext(ctx, `UPDATE nodes SET
		cert_previous = CASE WHEN cert_previous = '' THEN cert_serial ELSE cert_previous END,
		cert_serial = ? WHERE id = ?`, serial, nodeID)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to record certificate")
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, status.Error(codes.Unauthenticated, "node revoked")
	}
	if err := tx.Commit(); err != nil {
		return nil, status.Error(codes.Internal, "failed to commit certificate renewal")
	}
	return &takov1.CertificateResponse{NodeId: nodeID, CertPem: certPEM, CaPem: caPEM, NotAfter: expires}, nil
}

// VerifyNodeCert reports whether serial is the certificate currently issued to nodeID, or the one
// before it while the current was never seen. Seeing the current one ends the previous.
// A deleted node has no row, so its certificate is rejected immediately.
func (o *Orchestrator) VerifyNodeCert(ctx context.Context, nodeID, serial string) bool {
	return o.VerifyAgentCertificate(ctx, nodeID, serial, "")
}

func (o *Orchestrator) VerifyAgentCertificate(ctx context.Context, nodeID, serial, fingerprint string) bool {
	o.caRotationMu.RLock()
	defer o.caRotationMu.RUnlock()
	var current, previous, staged, stagedPrevious string
	var verified bool
	if err := o.db.QueryRowContext(ctx, `SELECT n.cert_serial, n.cert_previous, COALESCE(r.serial, ''),
		COALESCE(r.previous_serial, ''), COALESCE(r.verified, 0)
		FROM nodes n LEFT JOIN pki_rotation_nodes r ON r.node_id = n.id WHERE n.id = ?`, nodeID).
		Scan(&current, &previous, &staged, &stagedPrevious, &verified); err != nil {
		return false
	}
	matches := func(known string) bool {
		return known != "" && subtle.ConstantTimeCompare([]byte(known), []byte(serial)) == 1
	}
	if fingerprint != "" {
		if o.pki == nil {
			return false
		}
		active, next := o.pki.RotationFingerprints()
		expected := active
		if matches(staged) || matches(stagedPrevious) {
			expected = next
		}
		if fingerprint != expected {
			return false
		}
	}
	if !matches(current) {
		return matches(previous)
	}
	if previous != "" {
		if _, err := o.db.ExecContext(ctx, `UPDATE nodes SET cert_previous = '' WHERE id = ? AND cert_serial = ?`, nodeID, serial); err != nil {
			return false
		}
	}
	if fingerprint != "" && !verified && matches(staged) {
		if _, err := o.db.ExecContext(ctx, `UPDATE pki_rotation_nodes SET verified = 1, previous_serial = ''
			WHERE node_id = ? AND serial = ?`, nodeID, serial); err != nil {
			return false
		}
	}
	return true
}

// RevokeNode terminates the node's live stream. Its certificate is already unusable once the row is gone.
func (o *Orchestrator) RevokeNode(nodeID string) { o.agents.Revoke(nodeID) }

// RegisterNode refreshes a mutually authenticated node's metadata; nodeID comes from its certificate.
// The display name is only filled in while the node has none (empty or still its id), so a name an
// operator set is never overwritten by the agent's own id or hostname. The hostname is kept apart.
func (o *Orchestrator) RegisterNode(ctx context.Context, nodeID string, req *takov1.RegisterNodeRequest) (*takov1.RegisterNodeResponse, error) {
	res, err := o.db.ExecContext(ctx, `UPDATE nodes SET
		name = CASE WHEN (name = '' OR name = id) AND ? <> '' THEN ? ELSE name END,
		hostname = CASE WHEN ? NOT IN ('', id) THEN ? ELSE hostname END,
		ip_address = ?, public_ip = ?, status = 'online',
		cpu_total_cores = ?, memory_total_mb = ?, disk_total_gb = ?,
		docker_version = ?, os = ?, kernel_version = ?,
		last_heartbeat = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		req.GetName(), req.GetName(), req.GetName(), req.GetName(), req.GetIpAddress(), req.GetPublicIp(),
		int64(req.GetCpuTotalCores()), req.GetMemoryTotalMb(), req.GetDiskTotalGb(),
		req.GetDockerVersion(), req.GetOs(), req.GetKernelVersion(), nodeID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "database error: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, status.Error(codes.Unauthenticated, "node not found")
	}
	o.setIngressStatus(ctx, nodeID, req.GetIngressStatus())
	o.publishNodeOnline(nodeID, req.GetName())
	return &takov1.RegisterNodeResponse{
		NodeId:       nodeID,
		Status:       "registered",
		RegisteredAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// setIngressStatus stores the ingress state an agent reports. Older agents and unknown values
// leave the stored state untouched.
func (o *Orchestrator) setIngressStatus(ctx context.Context, nodeID, ingress string) {
	switch ingress {
	case "active", "disabled", "degraded":
		_, _ = o.db.ExecContext(ctx, `UPDATE nodes SET ingress_status = ? WHERE id = ?`, ingress, nodeID)
	}
}

func (o *Orchestrator) publishNodeOnline(nodeID, name string) {
	o.bus.Publish(events.Event{
		Type:    events.EventNodeStatusChanged,
		Payload: map[string]any{"node_id": nodeID, "status": "online", "name": name},
	})
}

func nodeParams(nodeID, role string, req *takov1.EnrollRequest) db.CreateNodeParams {
	name := req.GetName()
	if name == "" {
		name = nodeID
	}
	return db.CreateNodeParams{
		ID: nodeID, Name: name, IpAddress: req.GetIpAddress(), PublicIp: req.GetPublicIp(),
		Role: role, Status: "online", CpuTotalCores: 1, MemoryTotalMb: 1024, DiskTotalGb: 10,
		DockerVersion: "unknown", Os: "Linux",
	}
}

// WriteBootstrap lets the master's co-located agent enroll with no manual step, including on
// upgrades from pre-mTLS installs: it drops the CA certificate and a fresh single-use token bound
// to the master node into dir, which the agent reads on startup.
func (o *Orchestrator) WriteBootstrap(ctx context.Context, dir string) error {
	if o.pki == nil {
		return errors.New("certificate authority not ready")
	}
	token, err := o.IssueEnrollToken(ctx, 24*time.Hour, o.MasterNodeID())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), o.pki.CAPEM(), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "enroll-token"), []byte(token), 0o600)
}
