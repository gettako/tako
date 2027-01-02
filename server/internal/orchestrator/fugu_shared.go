package orchestrator

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// With Tako Pro, an address that Fugu banned on two services at the same time is refused by all that
// ban addresses, on every node. Nothing is stored for it: a shared ban follows from the bans it came
// from, so it ends with them, with the switch and with the license.

const fuguSharingKey = "fugu_shared_bans"

const (
	// fuguMaxShare is the longest that a shared ban goes on. Bans stay stored for a day after their end,
	// so the two that made it are there as long as it is.
	fuguMaxShare = 24 * time.Hour
	// fuguMaxShared is the most shared bans in the policy of a node, one for each address and service.
	fuguMaxShared = 5000
	fuguMaxExcept = 100
)

// FuguSharing is what an admin chose.
type FuguSharing struct {
	Enabled bool `json:"enabled"`
	// Except are addresses and networks whose bans are never shared.
	Except []string `json:"except"`
}

// FuguSharedBan is an address that all services refuse now.
type FuguSharedBan struct {
	ID string `json:"id"`
	// Address is a whole /64 network for IPv6.
	Address string          `json:"address"`
	Since   time.Time       `json:"since"`
	Until   time.Time       `json:"until"`
	From    []FuguBanSource `json:"from"`
}

// FuguBanSource is a service that banned an address by itself.
type FuguBanSource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
}

// sharesBans says whether a service takes part. One that never bans may be behind a CDN.
func (s FuguSettings) sharesBans() bool { return s.Mode == "block" && s.Ban != "" }

func (o *Orchestrator) FuguSharing(ctx context.Context) (FuguSharing, error) {
	s := FuguSharing{Except: []string{}}
	raw, err := o.setting(ctx, fuguSharingKey)
	if err != nil || raw == "" {
		return s, err
	}
	return s, json.Unmarshal([]byte(raw), &s)
}

// SetFuguSharing stores the choice. SyncAllFugu brings it to the nodes.
func (o *Orchestrator) SetFuguSharing(ctx context.Context, s FuguSharing) error {
	if s.Enabled {
		if has, err := o.hasTakoPro(ctx); err != nil {
			return err
		} else if !has {
			return ErrFuguBan("sharing bans needs an active license of Tako Pro")
		}
	}
	except := []string{}
	for _, text := range s.Except {
		network, err := fuguPrefix(text)
		if err != nil {
			return ErrFuguBan(err.Error())
		}
		if text = network.String(); !slices.Contains(except, text) {
			except = append(except, text)
		}
	}
	if len(except) > fuguMaxExcept {
		return ErrFuguBan(fmt.Sprintf("up to %d addresses and networks can be left out", fuguMaxExcept))
	}
	s.Except = except
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = o.queries.SetSetting(ctx, db.SetSettingParams{Key: fuguSharingKey, Value: string(raw)})
	return err
}

// fuguNeverShared are the networks whose addresses can stand for many visitors or for a node, and those
// that an admin left out.
func (o *Orchestrator) fuguNeverShared(ctx context.Context, except []string) ([]netip.Prefix, error) {
	proxies, err := o.fuguTrustedProxies(ctx)
	if err != nil {
		return nil, err
	}
	// Cloudflare also counts while nobody told Tako that a domain is behind it.
	out := slices.Concat(CloudflareRanges, fuguNetworks(proxies), fuguNetworks(except))
	nodes, err := o.queries.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		for _, text := range []string{n.IpAddress, n.PublicIp} {
			if network, err := fuguPrefix(text); err == nil {
				out = append(out, network)
			}
		}
	}
	return out, nil
}

// fuguCarrierNAT is like a private network, but netip does not count it as one.
var fuguCarrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// fuguMayShare refuses a private address too: on another node it is somebody else.
func fuguMayShare(from netip.Prefix, never []netip.Prefix) bool {
	ip := from.Addr()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !fuguCarrierNAT.Contains(ip) && !slices.ContainsFunc(never, from.Overlaps)
}

// fuguShares returns the shared bans, also those that ended in the last day, the longest first. There
// are none without a license or with the switch off.
func (o *Orchestrator) fuguShares(ctx context.Context) ([]FuguBan, error) {
	has, err := o.hasTakoPro(ctx)
	if err != nil || !has {
		return nil, err
	}
	sharing, err := o.FuguSharing(ctx)
	if err != nil || !sharing.Enabled {
		return nil, err
	}
	never, err := o.fuguNeverShared(ctx, sharing.Except)
	if err != nil {
		return nil, err
	}
	rows, err := o.db.QueryContext(ctx, `SELECT id, service_id, address, since, until, ended_at
		FROM fugu_bans WHERE manual = 0 ORDER BY since, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bans := map[netip.Prefix][]fuguOwnBan{}
	for rows.Next() {
		var b fuguOwnBan
		var address string
		var since, until, ended int64
		if err := rows.Scan(&b.id, &b.service, &address, &since, &until, &ended); err != nil {
			return nil, err
		}
		from, err := netip.ParsePrefix(address)
		if err != nil {
			return nil, err
		}
		b.since, b.until, b.end = time.UnixMilli(since), time.UnixMilli(until), time.UnixMilli(until)
		if ended != 0 {
			b.lifted, b.end = true, time.UnixMilli(ended)
		}
		bans[from] = append(bans[from], b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []FuguBan
	for from, own := range bans {
		if !fuguMayShare(from, never) {
			continue
		}
		for _, share := range shareFuguBans(own) {
			share.From = from
			out = append(out, share)
		}
	}
	slices.SortFunc(out, func(a, b FuguBan) int {
		return cmp.Or(b.Until.Compare(a.Until), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// fuguOwnBan is a ban that Fugu began.
type fuguOwnBan struct {
	id, service  string
	since, until time.Time
	end          time.Time // before until when it was lifted
	lifted       bool
}

// shareFuguBans finds when two services banned an address at the same time. bans are all of that
// address, the oldest first. A shared ban begins with the second one and has its ID, so that a visitor
// who names it leads to an event. It goes on until the later end of the two, unless one is lifted.
func shareFuguBans(bans []fuguOwnBan) (out []FuguBan) {
	for i, b := range bans {
		for _, a := range bans[:i] {
			if a.service == b.service || !a.end.After(b.since) {
				continue
			}
			until := b.since.Add(fuguMaxShare)
			if later := slices.MaxFunc([]time.Time{a.until, b.until}, time.Time.Compare); later.Before(until) {
				until = later
			}
			for _, one := range []fuguOwnBan{a, b} {
				if one.lifted && one.end.Before(until) {
					until = one.end
				}
			}
			last := len(out) - 1
			if last < 0 || out[last].Until.Before(b.since) {
				out = append(out, FuguBan{ID: b.id, Since: b.since, Until: until})
				last++
			} else if until.After(out[last].Until) {
				out[last].Until = until
			}
			for _, service := range []string{a.service, b.service} {
				if !slices.Contains(out[last].SharedFrom, service) {
					out[last].SharedFrom = append(out[last].SharedFrom, service)
				}
			}
		}
	}
	return out
}

// addFuguShares adds the shared bans that go on to a policy.
func (o *Orchestrator) addFuguShares(ctx context.Context, services map[string]FuguSettings, policy fuguPolicy) error {
	shares, err := o.fuguShares(ctx)
	if err != nil {
		return err
	}
	slugs := slices.DeleteFunc(slices.Sorted(maps.Keys(services)), func(slug string) bool { return !services[slug].sharesBans() })
	carried := 0
	for _, share := range shares {
		if !share.Until.After(time.Now()) || carried+len(slugs) > fuguMaxShared {
			break
		}
		for _, slug := range slugs {
			out := policy.Services[slug]
			out.Bans = append(out.Bans, fuguShutOut{ID: share.ID, Address: share.From.Addr().String(), Until: (share.Until.UnixMilli() + 999) / 1000})
			policy.Services[slug] = out
		}
		carried += len(slugs)
	}
	return nil
}

// carryFuguShares is carryFuguBans for every node, as a new ban may be the second one of its address.
func (o *Orchestrator) carryFuguShares(ctx context.Context) error {
	shares, err := o.fuguShares(ctx)
	if err != nil || len(shares) == 0 {
		return err
	}
	rows, err := o.db.QueryContext(ctx, "SELECT node_id FROM node_fugu")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var nodeID string
		if err := rows.Scan(&nodeID); err != nil {
			return err
		}
		o.carryFuguBans(nodeID)
	}
	return rows.Err()
}

// SharedFuguBans returns the shared bans that go on, the longest first.
func (o *Orchestrator) SharedFuguBans(ctx context.Context) ([]FuguSharedBan, error) {
	out := []FuguSharedBan{}
	shares, err := o.fuguShares(ctx)
	if err != nil {
		return nil, err
	}
	names, err := o.fuguServiceNames(ctx)
	if err != nil {
		return nil, err
	}
	for _, share := range shares {
		if share.Until.After(time.Now()) {
			b := share.describe()
			out = append(out, FuguSharedBan{ID: b.ID, Address: b.Address, Since: b.Since, Until: b.Until, From: names.of(share.SharedFrom)})
		}
	}
	return out, nil
}

// LiftSharedFuguBan ends all bans of an address on all services, also those by hand. One of them names
// it. It returns false when the address is not shut out everywhere.
func (o *Orchestrator) LiftSharedFuguBan(ctx context.Context, id string) (bool, error) {
	var address string
	err := o.db.QueryRowContext(ctx, "SELECT address FROM fugu_bans WHERE id = ?", id).Scan(&address)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	shares, err := o.fuguShares(ctx)
	if err != nil {
		return false, err
	}
	now := time.Now()
	if !slices.ContainsFunc(shares, func(s FuguBan) bool { return s.From.String() == address && s.Until.After(now) }) {
		return false, nil
	}
	_, err = o.db.ExecContext(ctx, "UPDATE fugu_bans SET ended_at = ?1 WHERE address = ?2 AND ended_at = 0 AND until > ?1", now.UnixMilli(), address)
	return err == nil, err
}

type fuguServiceNames map[string]FuguBanSource

func (o *Orchestrator) fuguServiceNames(ctx context.Context) (fuguServiceNames, error) {
	rows, err := o.db.QueryContext(ctx, "SELECT id, name, project_id FROM services")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := fuguServiceNames{}
	for rows.Next() {
		var s FuguBanSource
		if err := rows.Scan(&s.ID, &s.Name, &s.ProjectID); err != nil {
			return nil, err
		}
		out[s.ID] = s
	}
	return out, rows.Err()
}

func (n fuguServiceNames) of(ids []string) []FuguBanSource {
	out := []FuguBanSource{}
	for _, id := range ids {
		if s, ok := n[id]; ok {
			out = append(out, s)
		}
	}
	return out
}
