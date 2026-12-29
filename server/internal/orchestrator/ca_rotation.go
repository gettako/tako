package orchestrator

import (
	"context"
	"database/sql"
	"errors"
)

var ErrCANodesPending = errors.New("some nodes have not connected with a certificate from the new CA")

type CARotation struct {
	Current   string   `json:"currentFingerprint"`
	Next      string   `json:"nextFingerprint"`
	Remaining []string `json:"remainingNodes"`
}

func (o *Orchestrator) IssueNodeEnrollment(ctx context.Context, nodeID string) (token, fingerprint string, err error) {
	o.caRotationMu.RLock()
	defer o.caRotationMu.RUnlock()
	token, err = o.IssueEnrollToken(ctx, EnrollTokenTTL, nodeID)
	return token, o.pki.Fingerprint(), err
}

const pendingCANodes = `FROM nodes n LEFT JOIN pki_rotation_nodes r ON n.id = r.node_id
	WHERE n.cert_serial <> '' AND (r.node_id IS NULL OR r.serial <> n.cert_serial OR r.verified = 0)`

func (o *Orchestrator) CARotation(ctx context.Context) (CARotation, error) {
	o.caRotationMu.RLock()
	defer o.caRotationMu.RUnlock()
	current, next := o.pki.RotationFingerprints()
	out := CARotation{Current: current, Next: next, Remaining: []string{}}
	if next == "" {
		return out, nil
	}
	rows, err := o.db.QueryContext(ctx, `SELECT n.name `+pendingCANodes+` ORDER BY n.name, n.id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return out, err
		}
		out.Remaining = append(out.Remaining, name)
	}
	return out, rows.Err()
}

func (o *Orchestrator) StageCARotation(ctx context.Context) error {
	o.caRotationMu.Lock()
	defer o.caRotationMu.Unlock()
	return o.pki.StageRotation(ctx)
}

func (o *Orchestrator) FinalizeCARotation(ctx context.Context) error {
	o.caRotationMu.Lock()
	defer o.caRotationMu.Unlock()
	return o.pki.FinalizeRotation(ctx, func(tx *sql.Tx, _ string) error {
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 `+pendingCANodes+`)`).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return ErrCANodesPending
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM pki_rotation_nodes`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM enrollment_tokens WHERE used_at IS NULL`)
		return err
	})
}
