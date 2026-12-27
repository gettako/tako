package orchestrator

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// FuguCaught is a request that matched a rule, as Fugu logged it a moment ago. Later it is a FuguEvent.
type FuguCaught struct {
	ID       string
	At       time.Time
	ClientIP netip.Addr
	Method   string
	Host     string
	Path     string
	Query    string
	Stopped  bool
}

// FuguBan is an address that a service refuses for a while.
type FuguBan struct {
	ID           string
	ServiceID    string
	From         netip.Prefix
	Hosts        []string
	Since, Until time.Time
}

// FuguLog is the end of the log of a node's Fugu.
type FuguLog struct {
	Caught []FuguCaught
	banned []fuguLine
	// started is when Fugu forgot all bans, when that is in the log.
	started time.Time
}

// ReadFuguLog reads the last lines from the node itself, because the events come with the next
// heartbeat only.
func (o *Orchestrator) ReadFuguLog(ctx context.Context, nodeID string, lines int) (FuguLog, error) {
	text, err := o.DispatchContainerLogs(ctx, nodeID, "tako-fugu", lines)
	if err != nil {
		return FuguLog{}, err
	}
	return parseFuguLog(text), nil
}

func parseFuguLog(text string) FuguLog {
	var out FuguLog
	for raw := range strings.SplitSeq(text, "\n") {
		// Docker puts a time before each line.
		start := strings.IndexByte(raw, '{')
		var l fuguLine
		if start < 0 || json.Unmarshal([]byte(raw[start:]), &l) != nil {
			continue
		}
		switch l.Action {
		case "started":
			out.started = l.TS
		case "banned":
			out.banned = append(out.banned, l)
		case "blocked", "would_block":
			ip, err := netip.ParseAddr(l.ClientIP)
			if err != nil {
				continue
			}
			out.Caught = append(out.Caught, FuguCaught{
				ID: l.ID, At: l.TS, ClientIP: ip.Unmap(), Method: l.Method, Host: l.Host, Path: l.Path, Query: l.Query,
				Stopped: l.Action == "blocked",
			})
		}
	}
	return out
}

// FuguBans returns the bans of a node that should still last. Fugu logs only how a ban begins, and
// forgets it when it restarts or the setting changes.
func (o *Orchestrator) FuguBans(ctx context.Context, nodeID string, recent FuguLog) ([]FuguBan, error) {
	type service struct {
		id, slug string
		length   time.Duration
		hosts    []string
		ended    time.Time // no ban from before it is left
		allow    []netip.Prefix
	}
	rows, err := o.db.QueryContext(ctx, `SELECT s.id, s.slug, f.settings, max(f.bans_from, COALESCE((SELECT started_at FROM node_fugu n WHERE n.node_id = s.node_id), 0)), (SELECT COALESCE(json_group_array(d.domain), '[]') FROM service_domains d WHERE d.service_id = s.id)
		FROM services s JOIN service_fugu f ON f.service_id = s.id WHERE s.node_id = ?`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var services []service
	for rows.Next() {
		var s service
		var settings, domains string
		var ended int64
		if err := rows.Scan(&s.id, &s.slug, &settings, &ended, &domains); err != nil {
			return nil, err
		}
		if s.ended = time.UnixMilli(ended); recent.started.After(s.ended) {
			s.ended = recent.started
		}
		var set FuguSettings
		if err := json.Unmarshal([]byte(settings), &set); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(domains), &s.hosts); err != nil {
			return nil, err
		}
		for _, text := range set.Allow {
			if network, err := netip.ParsePrefix(text); err == nil {
				s.allow = append(s.allow, network)
			}
		}
		if s.length, err = time.ParseDuration(set.Ban); err == nil { // empty without bans
			services = append(services, s)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var bans []FuguBan
	now := time.Now()
	for _, s := range services {
		lines, err := o.fuguBanned(ctx, s.id, now.Add(-s.length))
		if err != nil {
			return nil, err
		}
		for _, l := range recent.banned {
			if l.Service == s.slug {
				lines = append(lines, l)
			}
		}
		for _, l := range lines {
			ip, err := netip.ParseAddr(l.ClientIP)
			if err != nil {
				continue
			}
			// As Fugu does it: a customer has a whole /64.
			bits := 32
			if ip = ip.Unmap(); ip.Is6() {
				bits = 64
			}
			if slices.ContainsFunc(s.allow, func(n netip.Prefix) bool { return n.Contains(ip) }) {
				continue // it is not checked any more
			}
			until := l.TS.Add(s.length)
			if l.TS.Before(s.ended) && s.ended.Before(until) {
				until = s.ended
			}
			bans = append(bans, FuguBan{
				ID: l.ID, ServiceID: s.id, From: netip.PrefixFrom(ip, bits).Masked(), Hosts: append([]string{l.Host}, s.hosts...),
				Since: l.TS, Until: until,
			})
		}
	}
	return bans, nil
}

// FuguBanned is an address that a service refuses now.
type FuguBanned struct {
	// Address is a whole /64 network for IPv6.
	Address string    `json:"address"`
	Until   time.Time `json:"until"`
}

// ServiceFuguBans returns the addresses that a service refuses now, the longest first. A new one is
// there after the next heartbeat of the node.
func (o *Orchestrator) ServiceFuguBans(ctx context.Context, nodeID, serviceID string) ([]FuguBanned, error) {
	out := []FuguBanned{}
	var installed bool
	if err := o.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM node_fugu WHERE node_id = ?)", nodeID).Scan(&installed); err != nil || !installed {
		return out, err
	}
	bans, err := o.FuguBans(ctx, nodeID, FuguLog{})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(bans, func(a, b FuguBan) int { return b.Until.Compare(a.Until) })
	seen := map[netip.Prefix]bool{}
	for _, b := range bans {
		if b.ServiceID != serviceID || !b.Until.After(time.Now()) || seen[b.From] {
			continue
		}
		seen[b.From] = true
		address := b.From.String()
		if b.From.IsSingleIP() {
			address = b.From.Addr().String()
		}
		out = append(out, FuguBanned{Address: address, Until: b.Until.UTC()})
	}
	return out, nil
}

func (o *Orchestrator) fuguBanned(ctx context.Context, serviceID string, since time.Time) ([]fuguLine, error) {
	rows, err := o.db.QueryContext(ctx, "SELECT id, at, client_ip, host FROM fugu_events WHERE service_id = ? AND action = 'banned' AND at > ?", serviceID, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []fuguLine
	for rows.Next() {
		var l fuguLine
		var at int64
		if err := rows.Scan(&l.ID, &at, &l.ClientIP, &l.Host); err != nil {
			return nil, err
		}
		l.TS = time.UnixMilli(at)
		out = append(out, l)
	}
	return out, rows.Err()
}
