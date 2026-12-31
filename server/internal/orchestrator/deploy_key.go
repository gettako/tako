package orchestrator

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/pem"
	"errors"
	"regexp"
	"strings"
	"time"

	"gettako.dev/tako/internal/security"
	"golang.org/x/crypto/ssh"
)

// DeployKey is the public half of the key that reads the repository of a service. Nothing returns
// the private one but the deploy, to the agent.
type DeployKey struct {
	PublicKey string    `json:"publicKey"`
	CreatedAt time.Time `json:"createdAt"`
}

var sshRepository = regexp.MustCompile(`^(?i:ssh://|[\w.-]+@[\w.-]+:)`)

// IsSSHRepository says whether git reaches the repository over SSH, which needs a key.
func IsSSHRepository(repo string) bool { return sshRepository.MatchString(strings.TrimSpace(repo)) }

// ServiceDeployKey returns nil for a service without a key.
func (o *Orchestrator) ServiceDeployKey(ctx context.Context, serviceID string) (*DeployKey, error) {
	var key DeployKey
	err := o.db.QueryRowContext(ctx, "SELECT public_key, created_at FROM service_deploy_keys WHERE service_id = ?", serviceID).Scan(&key.PublicKey, &key.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &key, nil
}

// NewDeployKey gives a service a key, in place of the one it may have.
func (o *Orchestrator) NewDeployKey(ctx context.Context, serviceID string) (*DeployKey, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		return nil, err
	}
	sealed, err := security.Encrypt(string(pem.EncodeToMemory(block)))
	if err != nil {
		return nil, err
	}
	sshKey, err := ssh.NewPublicKey(public)
	if err != nil {
		return nil, err
	}
	key := &DeployKey{PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshKey))) + " tako", CreatedAt: time.Now().UTC().Truncate(time.Second)}
	_, err = o.db.ExecContext(ctx, `INSERT INTO service_deploy_keys (service_id, public_key, private_key, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (service_id) DO UPDATE SET public_key = excluded.public_key, private_key = excluded.private_key, created_at = excluded.created_at`,
		serviceID, key.PublicKey, sealed, key.CreatedAt)
	if err != nil {
		return nil, err
	}
	return key, nil
}

// ensureDeployKey gives a service whose repository needs a key its first one.
func (o *Orchestrator) ensureDeployKey(ctx context.Context, serviceID, repo string) error {
	if !IsSSHRepository(repo) {
		return nil
	}
	key, err := o.ServiceDeployKey(ctx, serviceID)
	if err == nil && key == nil {
		_, err = o.NewDeployKey(ctx, serviceID)
	}
	return err
}

// deployPrivateKey returns the key for the agent, or "" when the repository needs none.
func (o *Orchestrator) deployPrivateKey(ctx context.Context, serviceID, repo string) (string, error) {
	if !IsSSHRepository(repo) {
		return "", nil
	}
	var sealed string
	err := o.db.QueryRowContext(ctx, "SELECT private_key FROM service_deploy_keys WHERE service_id = ?", serviceID).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("this repository is read over SSH and the service has no deploy key yet. Create one under Service settings → General, and add it to the repository")
	}
	if err != nil {
		return "", err
	}
	return security.Decrypt(sealed)
}
