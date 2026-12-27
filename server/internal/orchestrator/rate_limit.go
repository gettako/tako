package orchestrator

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gettako.dev/tako/internal/store/db"
)

// maxRateLimit is far above what one visitor sends, and keeps typing errors out.
const maxRateLimit = 100_000

// RateLimit is how many requests one address may send to a service. The zero value does not limit.
type RateLimit struct {
	// Average is the number of requests per second that keeps passing. 0 turns the limit off.
	Average int `json:"average"`
	// Burst is how many may come at once.
	Burst int `json:"burst"`
}

// Check refuses a limit that would shut everyone out.
func (l RateLimit) Check() error {
	switch {
	case l == RateLimit{}:
		return nil
	case l.Average < 1 || l.Average > maxRateLimit:
		return fmt.Errorf("requests per second must be between 1 and %d", maxRateLimit)
	case l.Burst < 1 || l.Burst > maxRateLimit:
		return fmt.Errorf("burst must be between 1 and %d", maxRateLimit)
	}
	return nil
}

// RateLimit returns the limit of a service.
func (o *Orchestrator) RateLimit(ctx context.Context, serviceID string) (RateLimit, error) {
	var l RateLimit
	err := o.db.QueryRowContext(ctx, "SELECT average, burst FROM service_rate_limits WHERE service_id = ?", serviceID).Scan(&l.Average, &l.Burst)
	if errors.Is(err, sql.ErrNoRows) {
		return RateLimit{}, nil
	}
	return l, err
}

func (o *Orchestrator) storeRateLimit(ctx context.Context, serviceID string, l RateLimit) error {
	if l == (RateLimit{}) {
		_, err := o.db.ExecContext(ctx, "DELETE FROM service_rate_limits WHERE service_id = ?", serviceID)
		return err
	}
	_, err := o.db.ExecContext(ctx, `INSERT INTO service_rate_limits (service_id, average, burst) VALUES (?, ?, ?)
		ON CONFLICT(service_id) DO UPDATE SET average = excluded.average, burst = excluded.burst`, serviceID, l.Average, l.Burst)
	return err
}

// SetRateLimit stores a checked limit and applies it to a running service. When the node cannot apply
// it nothing changes, so a service never reads as limited while it is not.
func (o *Orchestrator) SetRateLimit(ctx context.Context, srv db.Service, l RateLimit) error {
	before, err := o.RateLimit(ctx, srv.ID)
	if err != nil {
		return err
	}
	if l != (RateLimit{}) {
		if err := o.requireAgentAction(ctx, srv.NodeID, "rate-limit-probe", "limit requests"); err != nil {
			return err
		}
	}
	if err := o.storeRateLimit(ctx, srv.ID, l); err != nil {
		return err
	}
	if !o.routed(ctx, srv) {
		return nil
	}
	if err := o.SyncServiceRoutes(ctx, srv.ID); err != nil {
		return errors.Join(err, o.storeRateLimit(context.WithoutCancel(ctx), srv.ID, before))
	}
	return nil
}
