package orchestrator

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

const (
	// FuguStrictTrial is how long a service tries the strict profile.
	FuguStrictTrial = 7 * 24 * time.Hour
	// fuguImpactDays is how far back a preview looks.
	fuguImpactDays = 7
	fuguImpactRows = 50
)

// ErrFuguImpact says why there is nothing to preview or to try.
type ErrFuguImpact string

func (e ErrFuguImpact) Error() string { return string(e) }

// FuguImpact is what the next stricter setting of a service would have refused.
type FuguImpact struct {
	// Of is "block" for a service in monitor mode, and "strict" for one that blocks with standard.
	Of string `json:"of"`
	// Since is missing before the first trial of strict.
	Since *time.Time `json:"since,omitempty"`
	// Until is the end of a trial that goes on.
	Until *time.Time `json:"until,omitempty"`
	// Requests, Addresses and PathCount cover all paths, also those that Paths leaves out.
	Requests  int `json:"requests"`
	Addresses int `json:"addresses"`
	PathCount int `json:"pathCount"`
	// Paths are those with the most addresses first. Many visitors on one path are seldom an attack.
	Paths []FuguImpactPath `json:"paths"`
}

// FuguImpactPath is the part of one path.
type FuguImpactPath struct {
	Path string `json:"path"`
	// Reason is "rules", or "too_large" or "timeout" for a request without a verdict.
	Reason string `json:"reason"`
	// Rules are all that matched and are not skipped, each with all of its fields.
	Rules     []FuguMatch `json:"rules"`
	Requests  int         `json:"requests"`
	Addresses int         `json:"addresses"`
	// The newest request.
	At     time.Time `json:"at"`
	Method string    `json:"method"`
	Query  string    `json:"query,omitempty"`
}

var fuguImpactReasons = map[string]string{
	"would_block": "rules", "strict_would_block": "rules",
	"body_too_large": "too_large", "strict_body_too_large": "too_large",
	"engine_timeout": "timeout", "memory_full": "timeout", "strict_timeout": "timeout",
}

// FuguImpact counts what Block would refuse in monitor mode, and what Strict would on top of Standard.
// Rules that are skipped by now do not count.
func (o *Orchestrator) FuguImpact(ctx context.Context, serviceID string) (FuguImpact, error) {
	out := FuguImpact{Paths: []FuguImpactPath{}}
	s, _, err := o.FuguSettings(ctx, serviceID)
	if err != nil {
		return out, err
	}
	var settings, from, until int64
	err = o.db.QueryRowContext(ctx, "SELECT settings_from, strict_from, strict_until FROM service_fugu WHERE service_id = ?", serviceID).Scan(&settings, &from, &until)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	now := time.Now()
	table, since := "fugu_events", max(settings, now.AddDate(0, 0, -fuguImpactDays).UnixMilli())
	switch {
	case s.Mode == "monitor":
		out.Of = "block"
	case s.Mode == "block" && s.Profile == "standard":
		out.Of, table, since = "strict", "fugu_strict_finds", from
		if from == 0 {
			return out, nil
		}
		if until > now.UnixMilli() {
			at := time.UnixMilli(until).UTC()
			out.Until = &at
		}
	default:
		return out, ErrFuguImpact("nothing stricter is left for this service, or Fugu is off for it")
	}
	at := time.UnixMilli(since).UTC()
	out.Since = &at

	rows, err := o.db.QueryContext(ctx, "SELECT at, action, client_ip, method, path, query, rules FROM "+table+" WHERE service_id = ? AND at >= ? ORDER BY seq DESC", serviceID, since)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	type group struct {
		FuguImpactPath
		addresses map[string]bool
		fields    map[string][]string // by rule
	}
	groups := map[[2]string]*group{}
	addresses := map[string]bool{}
	for rows.Next() {
		var at int64
		var action, address, method, path, query, raw string
		if err := rows.Scan(&at, &action, &address, &method, &path, &query, &raw); err != nil {
			return out, err
		}
		reason, counts := fuguImpactReasons[action]
		if !counts {
			continue
		}
		var rules []FuguMatch
		if err := json.Unmarshal([]byte(raw), &rules); err != nil {
			return out, err
		}
		left := fuguActiveRules(path, rules, s.Exclusions)
		if len(rules) > 0 && len(left) == 0 {
			continue
		}
		key := [2]string{path, reason}
		g := groups[key]
		if g == nil {
			g = &group{
				FuguImpactPath: FuguImpactPath{Path: path, Reason: reason, At: time.UnixMilli(at).UTC(), Method: method, Query: query},
				addresses:      map[string]bool{}, fields: map[string][]string{},
			}
			groups[key] = g
		}
		for _, r := range left {
			g.fields[r.Name] = append(g.fields[r.Name], r.Variables...)
			slices.Sort(g.fields[r.Name])
			g.fields[r.Name] = slices.Compact(g.fields[r.Name])
		}
		g.Requests++
		g.addresses[address], addresses[address] = true, true
		out.Requests++
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, g := range groups {
		g.Addresses, g.Rules = len(g.addresses), []FuguMatch{}
		for _, name := range slices.Sorted(maps.Keys(g.fields)) {
			g.Rules = append(g.Rules, FuguMatch{Name: name, Variables: append([]string{}, g.fields[name]...)})
		}
		out.Paths = append(out.Paths, g.FuguImpactPath)
	}
	slices.SortFunc(out.Paths, func(a, b FuguImpactPath) int {
		return cmp.Or(b.Addresses-a.Addresses, b.Requests-a.Requests, strings.Compare(a.Path, b.Path), strings.Compare(a.Reason, b.Reason))
	})
	out.Addresses, out.PathCount = len(addresses), len(out.Paths)
	out.Paths = out.Paths[:min(fuguImpactRows, len(out.Paths))]
	return out, nil
}

// fuguActiveRules are the rules that still apply to a request, each once with all of its fields. The
// console does the same with an event.
func fuguActiveRules(path string, rules []FuguMatch, exclusions []FuguExclusion) []FuguMatch {
	var out []FuguMatch
	for _, r := range rules {
		if i := slices.IndexFunc(out, func(other FuguMatch) bool { return other.Name == r.Name }); i >= 0 {
			out[i].Variables = append(slices.Clone(out[i].Variables), r.Variables...)
		} else {
			out = append(out, r)
		}
	}
	return slices.DeleteFunc(out, func(r FuguMatch) bool {
		off := func(field string) bool {
			return slices.ContainsFunc(exclusions, func(e FuguExclusion) bool {
				below, all := strings.CutSuffix(e.Path, "*")
				return e.Rule == r.Name && (e.Field == "" || e.Field == field) && (e.Path == path || all && strings.HasPrefix(path, below))
			})
		}
		// Anything but a field cannot be skipped on its own.
		other := func(v string) bool { return !fuguField.MatchString(v) || strings.Contains(v, "_NAMES.") || !off(v) }
		return off("") || len(r.Variables) > 0 && !slices.ContainsFunc(r.Variables, other)
	})
}

// TryFuguStrict has a service that uses the standard profile note for a week what strict would refuse.
// It forgets the trial before. RequestFuguChange brings it to the node.
func (o *Orchestrator) TryFuguStrict(ctx context.Context, serviceID, nodeID string) error {
	s, _, err := o.FuguSettings(ctx, serviceID)
	if err != nil {
		return err
	}
	if s.Mode != "block" || s.Profile != "standard" {
		return ErrFuguImpact("only a service with Block and Standard can try Strict")
	}
	node, err := o.FuguNode(ctx, nodeID)
	if err != nil {
		return err
	}
	if !node.Installed {
		return ErrFuguImpact("the node of this service has no Fugu")
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now()
	if _, err := tx.ExecContext(ctx, "DELETE FROM fugu_strict_finds WHERE service_id = ?", serviceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE service_fugu SET strict_from = ?, strict_until = ? WHERE service_id = ?",
		now.UnixMilli(), now.Add(FuguStrictTrial).UnixMilli(), serviceID); err != nil {
		return err
	}
	return tx.Commit()
}

// StopFuguStrictTrial ends a trial early and keeps what it found. RequestFuguChange brings it to the node.
func (o *Orchestrator) StopFuguStrictTrial(ctx context.Context, serviceID string) error {
	_, err := o.db.ExecContext(ctx, "UPDATE service_fugu SET strict_until = 0 WHERE service_id = ?", serviceID)
	return err
}

// endFuguStrictTrials has CrowdSec give back the memory for the trials that are over.
func (o *Orchestrator) endFuguStrictTrials(ctx context.Context, nodeID string) error {
	res, err := o.db.ExecContext(ctx, `UPDATE service_fugu SET strict_until = 0 WHERE strict_until != 0 AND strict_until <= ?
		AND service_id IN (SELECT id FROM services WHERE node_id = ?)`, time.Now().UnixMilli(), nodeID)
	if err != nil {
		return err
	}
	if ended, err := res.RowsAffected(); err != nil || ended == 0 {
		return err
	}
	o.RequestFuguChange(nodeID)
	return nil
}

// recordFuguStrictFinds stores what strict would have refused. A line may come twice, or after the trial.
func (o *Orchestrator) recordFuguStrictFinds(ctx context.Context, nodeID string, req *takov1.HeartbeatRequest) error {
	var finds []fuguLine
	for _, raw := range req.GetFuguLog() {
		var l fuguLine
		// The samples of a test are no requests of visitors.
		if json.Unmarshal(raw, &l) == nil && l.ID != "" && strings.HasPrefix(l.Action, "strict_") && !strings.Contains(l.Path, "/tako-test-") {
			finds = append(finds, l)
		}
	}
	if len(finds) == 0 {
		return nil
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	services := map[string]bool{}
	for _, l := range finds {
		services[l.Service] = true
		if len(l.Rules) == 0 {
			l.Rules = json.RawMessage("[]")
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO fugu_strict_finds (id, service_id, at, action, client_ip, method, path, query, rules)
			SELECT ?1, s.id, ?2, ?3, ?4, ?5, ?6, ?7, ?8 FROM services s JOIN service_fugu f ON f.service_id = s.id
			WHERE s.node_id = ?9 AND s.slug = ?10 AND f.strict_from != 0 AND f.strict_from <= ?2`,
			l.ID, l.TS.UnixMilli(), l.Action, l.ClientIP, l.Method, l.Path, l.Query, string(l.Rules), nodeID, l.Service); err != nil {
			return fmt.Errorf("what strict would refuse: %w", err)
		}
	}
	for slug := range services {
		if _, err := tx.ExecContext(ctx, `DELETE FROM fugu_strict_finds WHERE seq <= (
			SELECT f.seq FROM fugu_strict_finds f JOIN services s ON s.id = f.service_id WHERE s.node_id = ?1 AND s.slug = ?2 ORDER BY f.seq DESC LIMIT 1 OFFSET ?3)
			AND service_id = (SELECT id FROM services WHERE node_id = ?1 AND slug = ?2)`, nodeID, slug, fuguMaxEventsPerService); err != nil {
			return err
		}
	}
	return tx.Commit()
}
