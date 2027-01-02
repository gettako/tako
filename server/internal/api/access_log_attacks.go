package api

import (
	"context"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// AccessLogAttack says that Fugu took a request for an attack.
type AccessLogAttack struct {
	// ID is that of the event, or of the event that began the ban.
	ID string `json:"id"`
	// Result is "blocked", "passed" in monitor mode, "banned" for a request of an address that is
	// shut out, or "unclear": there are requests like it that nothing tells from the attack.
	Result string `json:"result"`
}

// clockSlack is for the rounding of the times in both logs, which come from one clock.
const clockSlack = 2 * time.Millisecond

// markAttacks finds the requests that Fugu caught. Traefik cannot log what Fugu found without
// telling the visitor, so the two logs are compared.
func markAttacks(ctx context.Context, orch *orchestrator.Orchestrator, node db.Node, entries []TraefikAccessLogEntry, lines int) {
	protected := slices.ContainsFunc(entries, throughFugu)
	if !protected {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	caught, err := orch.ReadFuguLog(ctx, node.ID, lines)
	if err != nil {
		log.Printf("[tako-server] could not read the log of Fugu on %s: %v", node.ID, err)
	}
	matchCaught(entries, caught.Caught)
	if !slices.ContainsFunc(entries, mayBeBanned) {
		return
	}
	bans, err := orch.FuguBans(ctx, node.ID, caught)
	if err != nil {
		log.Printf("[tako-server] could not read the bans of Fugu on %s: %v", node.ID, err)
	}
	matchBans(entries, bans)
}

// throughFugu is false when Traefik went around Fugu because it was down.
func throughFugu(e TraefikAccessLogEntry) bool {
	return strings.HasPrefix(e.ServiceName, "tako_fugu@")
}

func mayBeBanned(e TraefikAccessLogEntry) bool {
	return e.Fugu == nil && e.StatusCode == http.StatusForbidden && throughFugu(e)
}

// matchCaught marks the requests that events are about. Requests and events that fit each other form
// a group. With as many events as requests all of them were caught. With fewer, nobody knows which.
func matchCaught(entries []TraefikAccessLogEntry, events []orchestrator.FuguCaught) {
	byIP := map[netip.Addr][]int{}
	for i, ev := range events {
		byIP[ev.ClientIP] = append(byIP[ev.ClientIP], i)
	}
	type group struct{ entries, events []int }
	groups := map[*group]bool{}
	of := make([]*group, len(events))
	for i, e := range entries {
		if !throughFugu(e) {
			continue
		}
		var mine *group
		for _, ip := range clientAddrs(e) {
			for _, n := range byIP[ip] {
				if !fits(e, events[n]) {
					continue
				}
				other := of[n]
				switch {
				case other == nil:
					other = &group{events: []int{n}}
					groups[other] = true
					of[n] = other
				case other == mine:
					continue
				}
				if mine == nil {
					mine = other
					continue
				}
				mine.entries = append(mine.entries, other.entries...)
				mine.events = append(mine.events, other.events...)
				for _, moved := range other.events {
					of[moved] = mine
				}
				delete(groups, other)
			}
		}
		if mine != nil {
			mine.entries = append(mine.entries, i)
		}
	}
	for g := range groups {
		slices.SortFunc(g.entries, func(a, b int) int { return entries[a].LoggedAt.Compare(entries[b].LoggedAt) })
		slices.SortFunc(g.events, func(a, b int) int { return events[a].At.Compare(events[b].At) })
		for n, i := range g.entries {
			ev := events[g.events[min(n, len(g.events)-1)]]
			result := "passed"
			switch {
			case len(g.entries) > len(g.events):
				result = "unclear"
			case ev.Stopped:
				result = "blocked"
			}
			entries[i].Fugu = &AccessLogAttack{ID: ev.ID, Result: result}
		}
	}
}

// rewrittenPath are the names of routers that send a path on as another one.
var rewrittenPath = regexp.MustCompile(`-path\d+(-|@)`)

func fits(e TraefikAccessLogEntry, ev orchestrator.FuguCaught) bool {
	began, err := time.Parse(time.RFC3339Nano, e.Timestamp)
	if err != nil {
		return false
	}
	ended := began.Add(time.Duration(e.DurationMs * float64(time.Millisecond)))
	if ev.At.Before(began.Add(-clockSlack)) || ev.At.After(ended.Add(clockSlack)) {
		return false
	}
	// 499 is a visitor who did not wait for the answer.
	if ev.Stopped && e.StatusCode != http.StatusForbidden && e.StatusCode != 499 {
		return false
	}
	where, query, _ := strings.Cut(e.Path, "?")
	return e.Method == ev.Method && hostname(e.Host) == hostname(ev.Host) && sameQuery(query, ev.Query) &&
		(rewrittenPath.MatchString(e.RouterName) || cleanPath(where) == cleanPath(ev.Path))
}

// clientAddrs are the visitor and the proxies before Traefik, when it trusts any.
func clientAddrs(e TraefikAccessLogEntry) []netip.Addr {
	var out []netip.Addr
	for part := range strings.SplitSeq(e.ClientIP, ",") {
		if ip, err := netip.ParseAddr(strings.TrimSpace(part)); err == nil {
			out = append(out, ip.Unmap())
		}
	}
	return out
}

func hostname(host string) string {
	return strings.ToLower((&url.URL{Host: host}).Hostname())
}

func cleanPath(p string) string {
	if plain, err := url.PathUnescape(p); err == nil {
		p = plain
	}
	return path.Clean("/" + p)
}

// sameQuery compares a query with what Fugu logged of it: "***" for the value of a credential, and
// "…" after a long one.
func sameQuery(sent, logged string) bool {
	start, cut := strings.CutSuffix(logged, "…")
	have, want := strings.Split(sent, "&"), strings.Split(start, "&")
	if len(have) < len(want) || !cut && len(have) != len(want) {
		return false
	}
	for i, w := range want {
		last := cut && i == len(want)-1
		name, hidden := strings.CutSuffix(w, "=***")
		switch {
		case w == have[i]:
		case hidden && strings.HasPrefix(have[i], name+"="):
		case last && strings.HasPrefix(have[i], w):
		case last && strings.Contains(w, "=*"): // the cut went through the stars
		default:
			return false
		}
	}
	return true
}

// matchBans marks what a banned address was refused. An answer other than a refusal shows that the
// ban is over, or that a shared one has not reached this node yet.
func matchBans(entries []TraefikAccessLogEntry, bans []orchestrator.FuguBan) {
	for _, ban := range bans {
		until := ban.Until
		var refused []int
		for i, e := range entries {
			began, err := time.Parse(time.RFC3339Nano, e.Timestamp)
			if err != nil || !throughFugu(e) || began.Before(ban.Since) || !began.Before(ban.Until) ||
				!slices.ContainsFunc(clientAddrs(e), ban.Covers) ||
				!slices.ContainsFunc(ban.Hosts, func(h string) bool { return hostname(h) == hostname(e.Host) }) {
				continue
			}
			switch {
			case mayBeBanned(e):
				refused = append(refused, i)
			case ban.SharedFrom == nil && e.StatusCode != http.StatusForbidden && e.StatusCode != 499 && began.Before(until):
				until = began
			}
		}
		for _, i := range refused {
			if began, _ := time.Parse(time.RFC3339Nano, entries[i].Timestamp); began.Before(until) {
				entries[i].Fugu = &AccessLogAttack{ID: ban.ID, Result: "banned"}
			}
		}
	}
}
