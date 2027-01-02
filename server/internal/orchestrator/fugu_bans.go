package orchestrator

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"
)

// FuguBan is an address that a service refuses for a while.
type FuguBan struct {
	ID        string
	ServiceID string
	From      netip.Prefix
	Hosts     []string
	Manual    bool
	// rules has all rules when the ban is one of them. From is empty then.
	rules []FuguRule
	Since time.Time
	Until time.Time // when it was lifted, if it was
	// SharedFrom has the IDs of the services whose bans made this one. Only a shared ban has them.
	SharedFrom []string
}

// Covers says whether an address is shut out.
func (b FuguBan) Covers(ip netip.Addr) bool {
	if b.rules == nil {
		return b.From.Contains(ip)
	}
	r := fuguDecides(b.rules, b.ServiceID, ip.Unmap())
	return r != nil && r.ID == b.ID
}

// FuguMaxBan is the longest ban that an operator can set.
const FuguMaxBan = 30 * 24 * time.Hour

// fuguMaxCarried is the most bans in the policy of a node, so that a crowd of attackers cannot make
// it huge. Fugu itself still holds the others until it restarts.
const fuguMaxCarried = 2000

// fuguCarryAfter is how long new bans wait until the policy carries them. Each change of the policy
// makes Fugu forget its last verdicts, so an attack must not cause one after another.
var fuguCarryAfter = time.Minute

// fuguFrom is what Fugu bans for an address: a customer has a whole /64.
func fuguFrom(ip netip.Addr) netip.Prefix {
	bits := 32
	if ip = ip.Unmap(); ip.Is6() {
		bits = 64
	}
	return netip.PrefixFrom(ip.WithZone(""), bits).Masked()
}

func fuguNetworks(list []string) (out []netip.Prefix) {
	for _, text := range list {
		if network, err := netip.ParsePrefix(text); err == nil {
			out = append(out, network)
		}
	}
	return out
}

func fuguCovers(networks []netip.Prefix, ip netip.Addr) bool {
	return slices.ContainsFunc(networks, func(n netip.Prefix) bool { return n.Contains(ip) })
}

// recordFuguBan stores a ban that Fugu began, unless a setting ended it since.
func recordFuguBan(ctx context.Context, tx *sql.Tx, serviceID string, l fuguLine) (bool, error) {
	ip, err := netip.ParseAddr(l.ClientIP)
	if err != nil {
		return false, nil
	}
	var raw string
	var from int64
	err = tx.QueryRowContext(ctx, "SELECT settings, bans_from FROM service_fugu WHERE service_id = ?", serviceID).Scan(&raw, &from)
	if errors.Is(err, sql.ErrNoRows) || err == nil && l.TS.UnixMilli() < from {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var s FuguSettings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return false, err
	}
	length, err := time.ParseDuration(s.Ban)
	if err != nil { // empty without bans
		return false, nil
	}
	res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO fugu_bans (id, service_id, address, host, since, until) VALUES (?, ?, ?, ?, ?, ?)",
		l.ID, serviceID, fuguFrom(ip).String(), l.Host, l.TS.UnixMilli(), l.TS.Add(length).UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// carryFuguBans brings new bans to the policy of their node, so that they hold after a restart.
func (o *Orchestrator) carryFuguBans(nodeID string) {
	s := o.fuguSync(nodeID)
	if s.carries.CompareAndSwap(false, true) {
		time.AfterFunc(fuguCarryAfter, func() {
			s.carries.Store(false)
			o.RequestFuguChange(nodeID)
		})
	}
}

// fuguShutOut is a ban in the policy.
type fuguShutOut struct {
	ID      string `json:"id"`
	Address string `json:"address"`
	Until   int64  `json:"until"` // in seconds
}

// addFuguBans adds the bans that go on, and the ids of those that ended early, to a policy.
func (o *Orchestrator) addFuguBans(ctx context.Context, services map[string]FuguSettings, policy fuguPolicy) error {
	rows, err := o.db.QueryContext(ctx, `SELECT s.slug, b.id, b.address, b.until, b.ended_at != 0
		FROM fugu_bans b JOIN services s ON s.id = b.service_id
		WHERE b.until > ? ORDER BY b.manual DESC, b.until DESC, b.id`, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	carried := 0
	for rows.Next() {
		var slug, id, address string
		var until int64
		var ended bool
		if err := rows.Scan(&slug, &id, &address, &until, &ended); err != nil {
			return err
		}
		out, here := policy.Services[slug]
		// Names are unique on a node, so the service is the one that is sent there.
		if !here || services[slug].Mode != "block" || carried == fuguMaxCarried {
			continue
		}
		if ended {
			out.Lifted = append(out.Lifted, id)
		} else {
			from, err := netip.ParsePrefix(address)
			if err != nil {
				return err
			}
			out.Bans = append(out.Bans, fuguShutOut{ID: id, Address: from.Addr().String(), Until: (until + 999) / 1000})
		}
		policy.Services[slug] = out
		carried++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return o.addFuguShares(ctx, services, policy)
}

// FuguBans returns the bans of a node, also those that ended in the last day. recent adds the ones
// that did not come with a heartbeat yet.
func (o *Orchestrator) FuguBans(ctx context.Context, nodeID string, recent FuguLog) ([]FuguBan, error) {
	type service struct {
		id     string
		hosts  []string
		length time.Duration
		from   int64
	}
	rules, err := o.fuguRulesAt(ctx, time.Now().AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	rows, err := o.db.QueryContext(ctx, `SELECT s.id, s.slug, f.settings, f.bans_from, (SELECT COALESCE(json_group_array(d.domain), '[]') FROM service_domains d WHERE d.service_id = s.id)
		FROM services s JOIN service_fugu f ON f.service_id = s.id WHERE s.node_id = ?1 AND EXISTS (SELECT 1 FROM node_fugu WHERE node_id = ?1)`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID, bySlug := map[string]service{}, map[string]service{}
	for rows.Next() {
		var s service
		var slug, settings, domains string
		if err := rows.Scan(&s.id, &slug, &settings, &s.from, &domains); err != nil {
			return nil, err
		}
		var set FuguSettings
		if err := json.Unmarshal([]byte(settings), &set); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(domains), &s.hosts); err != nil {
			return nil, err
		}
		if set.Mode != "block" {
			continue // it refuses nobody
		}
		s.length, _ = time.ParseDuration(set.Ban) // empty without bans
		byID[s.id], bySlug[slug] = s, s
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var bans []FuguBan
	for _, r := range rules {
		if !r.Enabled || r.Action != "deny" || !r.onlyAddresses() {
			continue
		}
		ban := FuguBan{ID: r.ID, Manual: true, rules: rules, Since: r.Since, Until: time.Now().AddDate(1, 0, 0)}
		if r.Until != nil {
			ban.Until = *r.Until
		}
		for _, s := range byID {
			if r.ServiceID == "" || r.ServiceID == s.id {
				ban.ServiceID, ban.Hosts = s.id, s.hosts
				bans = append(bans, ban)
			}
		}
	}
	seen := map[string]bool{}
	add := func(s service, b FuguBan, host string) {
		if seen[b.ID] || fuguLetsIn(rules, s.id, b.From.Addr()) { // it is not refused any more
			return
		}
		seen[b.ID] = true
		b.ServiceID, b.Hosts = s.id, append([]string{host}, s.hosts...)
		bans = append(bans, b)
	}
	stored, err := o.db.QueryContext(ctx, `SELECT b.id, b.service_id, b.address, b.host, b.since, iif(b.ended_at != 0, b.ended_at, b.until), b.manual
		FROM fugu_bans b JOIN services s ON s.id = b.service_id WHERE s.node_id = ? ORDER BY b.id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer stored.Close()
	for stored.Next() {
		var b FuguBan
		var serviceID, address, host string
		var since, until int64
		if err := stored.Scan(&b.ID, &serviceID, &address, &host, &since, &until, &b.Manual); err != nil {
			return nil, err
		}
		s, ok := byID[serviceID]
		if !ok {
			continue
		}
		if b.From, err = netip.ParsePrefix(address); err != nil {
			return nil, err
		}
		b.Since, b.Until = time.UnixMilli(since), time.UnixMilli(until)
		add(s, b, host)
	}
	if err := stored.Err(); err != nil {
		return nil, err
	}
	for _, l := range recent.banned {
		s, ok := bySlug[l.Service]
		ip, err := netip.ParseAddr(l.ClientIP)
		if !ok || err != nil || s.length == 0 || l.TS.UnixMilli() < s.from {
			continue
		}
		add(s, FuguBan{ID: l.ID, From: fuguFrom(ip), Since: l.TS, Until: l.TS.Add(s.length)}, l.Host)
	}
	shares, err := o.fuguShares(ctx)
	if err != nil {
		return nil, err
	}
	for _, share := range shares {
		for _, s := range byID {
			if s.length > 0 && !fuguLetsIn(rules, s.id, share.From.Addr()) {
				share.ServiceID, share.Hosts = s.id, s.hosts
				bans = append(bans, share)
			}
		}
	}
	return bans, nil
}

// FuguBanned is an address that a service refuses now.
type FuguBanned struct {
	ID string `json:"id"`
	// Address is a whole /64 network for IPv6.
	Address string    `json:"address"`
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	// Manual is true when an operator banned it.
	Manual bool `json:"manual"`
	// SharedFrom are the services whose bans made all others refuse it too.
	SharedFrom []FuguBanSource `json:"sharedFrom,omitempty"`
}

// ServiceFuguBans returns the addresses that this service refuses now, without those of rules, the
// longest first. A new one is there after the next heartbeat of the node.
func (o *Orchestrator) ServiceFuguBans(ctx context.Context, nodeID, serviceID string) ([]FuguBanned, error) {
	out := []FuguBanned{}
	bans, err := o.FuguBans(ctx, nodeID, FuguLog{})
	if err != nil {
		return nil, err
	}
	bans = slices.DeleteFunc(bans, func(b FuguBan) bool {
		return b.rules != nil || b.ServiceID != serviceID || !b.Until.After(time.Now())
	})
	slices.SortFunc(bans, func(a, b FuguBan) int {
		return cmp.Or(b.Until.Compare(a.Until), cmp.Compare(a.ID, b.ID))
	})
	names, err := o.fuguServiceNames(ctx)
	if err != nil {
		return nil, err
	}
	at := map[netip.Prefix]int{}
	for _, b := range bans {
		i, seen := at[b.From]
		if !seen {
			i = len(out)
			at[b.From] = i
			out = append(out, b.describe())
		}
		if b.SharedFrom != nil {
			out[i].SharedFrom = names.of(b.SharedFrom)
		}
	}
	return out, nil
}

func (b FuguBan) describe() FuguBanned {
	address := b.From.String()
	if b.From.IsSingleIP() {
		address = b.From.Addr().String()
	}
	return FuguBanned{ID: b.ID, Address: address, Since: b.Since.UTC(), Until: b.Until.UTC(), Manual: b.Manual}
}

// ErrFuguBan is why an address cannot be banned.
type ErrFuguBan string

func (e ErrFuguBan) Error() string { return string(e) }

// BanFuguAddress has a service refuse an address for a while. RequestFuguChange brings it to the
// node.
func (o *Orchestrator) BanFuguAddress(ctx context.Context, nodeID, serviceID string, ip netip.Addr, length time.Duration) (id string, err error) {
	if length < time.Minute || length > FuguMaxBan {
		return "", ErrFuguBan(fmt.Sprintf("a ban lasts from 1 minute to %d days", FuguMaxBan/(24*time.Hour)))
	}
	var installed bool
	if err := o.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM node_fugu WHERE node_id = ?)", nodeID).Scan(&installed); err != nil {
		return "", err
	}
	s, _, err := o.FuguSettings(ctx, serviceID)
	if err != nil {
		return "", err
	}
	rules, err := o.FuguRules(ctx)
	if err != nil {
		return "", err
	}
	proxies, err := o.fuguTrustedProxies(ctx)
	if err != nil {
		return "", err
	}
	ip = ip.Unmap()
	switch {
	case !installed:
		return "", ErrFuguBan("Fugu is not installed on the node of this service")
	case s.Mode != "block":
		return "", ErrFuguBan("this service only refuses requests in Block mode")
	case fuguLetsIn(rules, serviceID, ip):
		return "", ErrFuguBan("a rule allows this address")
	case fuguCovers(fuguNetworks(proxies), ip):
		return "", ErrFuguBan("this address belongs to a proxy in front of Tako, so a ban would shut out many visitors")
	}
	id = rand.Text()
	now := time.Now()
	_, err = o.db.ExecContext(ctx, "INSERT INTO fugu_bans (id, service_id, address, since, until, manual) VALUES (?, ?, ?, ?, ?, 1)",
		id, serviceID, fuguFrom(ip).String(), now.UnixMilli(), now.Add(length).UnixMilli())
	return id, err
}

// LiftFuguBan ends all bans of an address, which one of them names, and those of all services when the
// ban is shared. It returns false when there is no such ban. SyncAllFugu brings it to the nodes.
func (o *Orchestrator) LiftFuguBan(ctx context.Context, serviceID, id string) (bool, error) {
	s, _, err := o.FuguSettings(ctx, serviceID)
	if err != nil {
		return false, err
	}
	if s.sharesBans() {
		if lifted, err := o.LiftSharedFuguBan(ctx, id); lifted || err != nil {
			return lifted, err
		}
	}
	now := time.Now().UnixMilli()
	res, err := o.db.ExecContext(ctx, `UPDATE fugu_bans SET ended_at = ?1 WHERE service_id = ?2 AND ended_at = 0 AND until > ?1
		AND address = (SELECT address FROM fugu_bans WHERE id = ?3 AND service_id = ?2)`, now, serviceID, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
