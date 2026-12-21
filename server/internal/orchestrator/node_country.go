package orchestrator

import (
	"context"
	"strings"

	"gettako.dev/tako/internal/store/db"
)

// SetCountryResolver gives the orchestrator a local lookup from a public IP to an ISO country
// code. Without one, nodes keep whatever country they have.
func (o *Orchestrator) SetCountryResolver(fn func(ip string) string) {
	if fn == nil {
		o.countryOf.Store(nil)
		return
	}
	o.countryOf.Store(&fn)
}

// nodeCountryFor is the country a node's own public IP resolves to, or "" for a private,
// unknown or unresolvable address. Nothing is guessed from the private address.
func (o *Orchestrator) nodeCountryFor(node db.Node) (string, bool) {
	fn := o.countryOf.Load()
	if fn == nil {
		return "", false
	}
	return strings.ToUpper((*fn)(strings.TrimSpace(node.PublicIp))), true
}

// resolveNodeCountry keeps an automatic node's country in step with its public IP. A manual
// location is never changed (the update itself is guarded by location_source in SQL). The IP is
// looked up in the bundled offline database and goes nowhere else.
func (o *Orchestrator) resolveNodeCountry(ctx context.Context, node db.Node) {
	if node.LocationSource == "manual" {
		return
	}
	cc, ok := o.nodeCountryFor(node)
	if !ok || cc == node.LocationCountry {
		return
	}
	_ = o.queries.UpdateNodeCountry(ctx, db.UpdateNodeCountryParams{LocationCountry: cc, ID: node.ID})
}

// ResolveNodeCountryNow re-resolves one node, for after a reset to automatic.
func (o *Orchestrator) ResolveNodeCountryNow(ctx context.Context, nodeID string) {
	if node, err := o.queries.GetNodeByID(ctx, nodeID); err == nil {
		o.resolveNodeCountry(ctx, node)
	}
}
