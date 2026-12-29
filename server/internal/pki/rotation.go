package pki

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var ErrRotationPending = errors.New("a CA rotation is already pending")
var ErrNoRotation = errors.New("there is no pending CA rotation")

// RotationFingerprints lists the issuer agents currently pin and the one they can move to.
func (a *Authority) RotationFingerprints() (active, next string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	active = Fingerprint(a.active.caCert.Raw)
	if a.next != nil {
		next = Fingerprint(a.next.caCert.Raw)
	}
	return active, next
}

// StageRotation enables the next root for client certificate verification. The master continues
// to serve its current certificate while agents migrate.
func (a *Authority) StageRotation(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.next != nil {
		return ErrRotationPending
	}
	root, keyEnc, err := generateIssuer()
	if err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE pki_authority SET next_ca_cert_pem = ?, next_ca_key_enc = ?,
		original_ca_cert_pem = COALESCE(NULLIF(original_ca_cert_pem, ''), ca_cert_pem) WHERE id = 1`,
		string(root.caPEM), keyEnc); err != nil {
		return err
	}
	if a.original == nil {
		a.original = a.active.caCert
	}
	a.next = root
	return nil
}

// SignStagedNode issues a certificate only for the authority the agent explicitly pinned.
func (a *Authority) SignStagedNode(csrPEM, nodeID, fingerprint string) (certPEM, serial, caPEM string, expires int64, err error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.next == nil || fingerprint != Fingerprint(a.next.caCert.Raw) {
		return "", "", "", 0, ErrNoRotation
	}
	certPEM, serial, until, err := a.next.signNode(csrPEM, nodeID)
	return certPEM, serial, string(a.next.caPEM), until.Unix(), err
}

// FinalizeRotation switches the master certificate and accepted roots in one step once ready
// verifies that the nodes have connected with certificates from the staged authority.
func (a *Authority) FinalizeRotation(ctx context.Context, ready func(*sql.Tx, string) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.next == nil {
		return ErrNoRotation
	}
	leaf := a.server.Leaf
	if leaf == nil {
		return errors.New("current master certificate is missing")
	}
	sans := append([]string(nil), leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		sans = append(sans, ip.String())
	}
	pair, chain, key, err := a.next.serverCertificate(sans)
	if err != nil {
		return err
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := ready(tx, Fingerprint(a.next.caCert.Raw)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pki_authority
		SET ca_cert_pem = next_ca_cert_pem, ca_key_enc = next_ca_key_enc, next_ca_cert_pem = '',
		next_ca_key_enc = '', server_cert_pem = ?, server_key_enc = ? WHERE id = 1`, chain, key); err != nil {
		return fmt.Errorf("could not promote the staged CA: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.active, a.next, a.server = a.next, nil, pair
	return nil
}
