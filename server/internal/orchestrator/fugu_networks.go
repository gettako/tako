package orchestrator

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// FuguNetwork is a network that no service refuses, or that every service in block mode does.
type FuguNetwork struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // allow or ban
	// Network is in CIDR form, also for a single address.
	Network string    `json:"network"`
	Since   time.Time `json:"since"`
	// Until is missing without an end.
	Until *time.Time `json:"until,omitempty"`
}

// fuguMaxNetworks keeps the policy small, as Fugu compares each request with all of them.
const fuguMaxNetworks = 1000

// FuguNetworks returns what counts now, the newest first.
func (o *Orchestrator) FuguNetworks(ctx context.Context) ([]FuguNetwork, error) {
	return o.fuguNetworksAt(ctx, time.Now())
}

// fuguNetworksAt also returns the bans that ended after a time.
func (o *Orchestrator) fuguNetworksAt(ctx context.Context, at time.Time) ([]FuguNetwork, error) {
	rows, err := o.db.QueryContext(ctx, "SELECT id, kind, network, since, until FROM fugu_networks WHERE until = 0 OR until > ? ORDER BY since DESC, id", at.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FuguNetwork{}
	for rows.Next() {
		var n FuguNetwork
		var since, until int64
		if err := rows.Scan(&n.ID, &n.Kind, &n.Network, &since, &until); err != nil {
			return nil, err
		}
		n.Since = time.UnixMilli(since).UTC()
		if until != 0 {
			end := time.UnixMilli(until).UTC()
			n.Until = &end
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// fuguKind returns the networks of one kind.
func fuguKind(list []FuguNetwork, kind string) (out []string) {
	for _, n := range list {
		if n.Kind == kind {
			out = append(out, n.Network)
		}
	}
	return out
}

// AddFuguNetwork stores a network, or the new end of one that is there. A length of 0 is for good.
// own is the address of who asks.
func (o *Orchestrator) AddFuguNetwork(ctx context.Context, kind, text string, length time.Duration, own string) (id string, err error) {
	if kind != "allow" && kind != "ban" {
		return "", ErrFuguBan("kind must be allow or ban")
	}
	if length != 0 && (kind == "allow" || length < time.Minute || length > FuguMaxBan) {
		return "", ErrFuguBan(fmt.Sprintf("a ban lasts from 1 minute to %d days, or for good", FuguMaxBan/(24*time.Hour)))
	}
	text = strings.TrimSpace(text)
	if ip, err := netip.ParseAddr(text); err == nil && kind == "ban" {
		text = fuguFrom(ip).String()
	}
	if text, err = fuguNetwork(text); err != nil {
		return "", ErrFuguBan(err.Error())
	}
	network := netip.MustParsePrefix(text).Masked()
	if network.Addr().Is4In6() {
		return "", ErrFuguBan("write this network as an IPv4 one")
	}
	list, err := o.FuguNetworks(ctx)
	if err != nil {
		return "", err
	}
	if len(list) >= fuguMaxNetworks {
		return "", ErrFuguBan(fmt.Sprintf("there are %d entries already, which is the most", fuguMaxNetworks))
	}
	if kind == "ban" {
		if err := o.mayBanFugu(ctx, network, fuguNetworks(fuguKind(list, "allow")), own); err != nil {
			return "", err
		}
	}
	now, until := time.Now(), int64(0)
	if length != 0 {
		until = now.Add(length).UnixMilli()
	}
	err = o.db.QueryRowContext(ctx, `INSERT INTO fugu_networks (id, kind, network, since, until) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (kind, network) DO UPDATE SET id = excluded.id, since = excluded.since, until = excluded.until RETURNING id`,
		rand.Text(), kind, network.String(), now.UnixMilli(), until).Scan(&id)
	return id, err
}

// mayBanFugu refuses a ban that would shut out who asks, a node, or everybody behind a proxy.
func (o *Orchestrator) mayBanFugu(ctx context.Context, network netip.Prefix, allow []netip.Prefix, own string) error {
	for _, a := range allow {
		if a.Bits() <= network.Bits() && a.Contains(network.Addr()) {
			return ErrFuguBan(fmt.Sprintf("%s is allowed, so a ban would do nothing", a))
		}
	}
	proxies, err := fuguTrustedProxies()
	if err != nil {
		return err
	}
	for _, p := range fuguNetworks(proxies) {
		if p.Overlaps(network) {
			return ErrFuguBan("this includes a proxy in front of Tako, so a ban would shut out many visitors")
		}
	}
	hits := func(text string) bool {
		ip, err := netip.ParseAddr(text)
		ip = ip.Unmap()
		return err == nil && network.Contains(ip) && !fuguCovers(allow, ip)
	}
	if hits(own) {
		return ErrFuguBan(fmt.Sprintf("this includes your own address, %s. Allow that one first", own))
	}
	nodes, err := o.queries.ListNodes(ctx)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		for _, address := range []string{n.IpAddress, n.PublicIp} {
			if hits(address) {
				return ErrFuguBan(fmt.Sprintf("this includes the address of node %s, %s. Allow that one first", n.Name, address))
			}
		}
	}
	return nil
}

// RemoveFuguNetwork returns the kind of what it removed, and nothing when there was no such entry.
func (o *Orchestrator) RemoveFuguNetwork(ctx context.Context, id string) (kind string, err error) {
	rows, err := o.db.QueryContext(ctx, "DELETE FROM fugu_networks WHERE id = ? RETURNING kind", id)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if rows.Next() {
		err = rows.Scan(&kind)
	}
	return kind, errors.Join(err, rows.Err())
}

// fuguNetworkBan is a ban for all services in the policy.
type fuguNetworkBan struct {
	ID      string `json:"id"`
	Network string `json:"network"`
	Until   int64  `json:"until,omitempty"` // in seconds
}

func (o *Orchestrator) addFuguNetworks(ctx context.Context, policy *fuguPolicy) error {
	list, err := o.FuguNetworks(ctx)
	if err != nil {
		return err
	}
	policy.Allow = fuguKind(list, "allow")
	for _, n := range list {
		if n.Kind == "ban" {
			ban := fuguNetworkBan{ID: n.ID, Network: n.Network}
			if n.Until != nil {
				ban.Until = (n.Until.UnixMilli() + 999) / 1000
			}
			policy.Bans = append(policy.Bans, ban)
		}
	}
	return nil
}
