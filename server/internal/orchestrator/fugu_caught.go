package orchestrator

import (
	"context"
	"encoding/json"
	"net/netip"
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
	}
	rows, err := o.db.QueryContext(ctx, `SELECT s.id, s.slug, f.settings, (SELECT COALESCE(json_group_array(d.domain), '[]') FROM service_domains d WHERE d.service_id = s.id)
		FROM services s JOIN service_fugu f ON f.service_id = s.id WHERE s.node_id = ?`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var services []service
	for rows.Next() {
		var s service
		var settings, domains string
		if err := rows.Scan(&s.id, &s.slug, &settings, &domains); err != nil {
			return nil, err
		}
		var set FuguSettings
		if err := json.Unmarshal([]byte(settings), &set); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(domains), &s.hosts); err != nil {
			return nil, err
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
			until := l.TS.Add(s.length)
			if l.TS.Before(recent.started) && recent.started.Before(until) {
				until = recent.started
			}
			bans = append(bans, FuguBan{
				ID: l.ID, From: netip.PrefixFrom(ip, bits).Masked(), Hosts: append([]string{l.Host}, s.hosts...),
				Since: l.TS, Until: until,
			})
		}
	}
	return bans, nil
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
