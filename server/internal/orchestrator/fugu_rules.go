package orchestrator

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gettako.dev/tako/internal/geoip"
)

// FuguRule allows or refuses requests before CrowdSec is asked. The first one that matches decides.
type FuguRule struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Action is allow, watch or deny. A watched request is let in too, but its attacks are logged.
	Action  string `json:"action"`
	Enabled bool   `json:"enabled"`
	// ServiceID is empty when the rule is for all services.
	ServiceID string `json:"serviceId,omitempty"`
	// Any holds groups of conditions. All conditions of one group have to hold.
	Any [][]FuguCondition `json:"any"`
	// Since is the last change.
	Since time.Time `json:"since"`
	// Until is missing without an end.
	Until *time.Time `json:"until,omitempty"`
	// Only DescribeFuguRules sets these. Idle is why a deny rule refuses nothing now, and Matches is
	// how many requests the rule decided.
	Idle      string     `json:"idle,omitempty"`
	Matches   int64      `json:"matches"`
	LastMatch *time.Time `json:"lastMatch,omitempty"`
	// geo looks up addresses, and is missing while conditions on them count for nothing.
	geo *fuguGeo
}

// FuguCondition holds when its value fits, or does not fit with Not.
type FuguCondition struct {
	Field string `json:"field"` // ip, path, host, method or user_agent
	// Is is equal, contains, below for a path, in for a network, and country or asn. These two take
	// more than one value, separated by commas, and need Tako Pro.
	Is    string `json:"is"`
	Not   bool   `json:"not,omitempty"`
	Value string `json:"value"`
}

// These keep the policy small, as Fugu compares each request with all of it.
const (
	fuguMaxRules = 200
	fuguMaxParts = 100 // conditions of a rule
)

var fuguFields = map[string][]string{
	"ip":         {"equal", "in", "country", "asn"},
	"path":       {"equal", "below", "contains"},
	"host":       {"equal", "contains"},
	"user_agent": {"equal", "contains"},
	"method":     {"equal"},
}

// check refuses what Fugu would refuse, and writes the value as Fugu reads it.
func (c *FuguCondition) check() error {
	if !slices.Contains(fuguFields[c.Field], c.Is) {
		return fmt.Errorf("a condition on %q cannot use %q", c.Field, c.Is)
	}
	if c.geo() {
		return c.checkGeo()
	}
	v := strings.TrimSpace(c.Value)
	if v == "" || utf8.RuneCountInString(v) > 500 {
		return errors.New("a condition needs a value of up to 500 characters")
	}
	switch {
	case c.Field == "ip":
		network, err := fuguPrefix(v)
		if err != nil {
			return err
		}
		if c.Is == "equal" && !network.IsSingleIP() {
			return fmt.Errorf("%s is a network, not one address", v)
		}
		v = network.String()
	case c.Field == "path" && c.Is != "contains":
		if !strings.HasPrefix(v, "/") || strings.ContainsAny(v, `*?#%;\`) || c.Is == "below" && path.Clean(v) == "/" {
			return fmt.Errorf("path %q must look like /wp-admin", v)
		}
	case c.Field == "user_agent" && len(v) < 3:
		return fmt.Errorf("user agent %q must have at least 3 characters", v)
	case c.Field == "method":
		v = strings.ToUpper(v)
	}
	c.Value = v
	return nil
}

// fuguPrefix reads an address or a network, without the bits that do not count.
func fuguPrefix(text string) (netip.Prefix, error) {
	text, err := fuguNetwork(strings.TrimSpace(text))
	if err != nil {
		return netip.Prefix{}, err
	}
	network := netip.MustParsePrefix(text).Masked()
	if network.Addr().Is4In6() {
		return network, errors.New("write this network as an IPv4 one")
	}
	return network, nil
}

func (r *FuguRule) check() error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || utf8.RuneCountInString(r.Name) > 100 {
		return errors.New("a rule needs a name of up to 100 characters")
	}
	if !slices.Contains([]string{"allow", "watch", "deny"}, r.Action) {
		return errors.New("action must be allow, watch or deny")
	}
	parts := 0
	for _, group := range r.Any {
		if len(group) == 0 {
			parts = 0
			break
		}
		parts += len(group)
		for i := range group {
			if err := group[i].check(); err != nil {
				return err
			}
			// Such a rule ends with the license. One that lets visitors in would shut them out then.
			if group[i].geo() && r.Action != "deny" {
				return errors.New("only a deny rule can look at countries and networks")
			}
			if group[i].geo() && r.ServiceID == "" {
				return errors.New("a rule on countries or networks is for one service")
			}
		}
	}
	if parts == 0 || parts > fuguMaxParts {
		return fmt.Errorf("a rule needs from 1 to %d conditions", fuguMaxParts)
	}
	return nil
}

// onlyAddresses says whether the rule looks at nothing else. Fugu does not log what such a rule
// refuses, or a banned address could fill the log.
func (r FuguRule) onlyAddresses() bool {
	return !slices.ContainsFunc(slices.Concat(r.Any...), func(c FuguCondition) bool { return c.Field != "ip" })
}

// fuguDecides returns the rule that decides about every request of an address to a service, if there is
// one.
func fuguDecides(rules []FuguRule, serviceID string, ip netip.Addr) *FuguRule {
	return fuguDecidesOn(rules, serviceID, fuguSeen{ip: ip})
}

// fuguSeen is a request as the rules see it. Without a method, only the address is known.
type fuguSeen struct {
	ip                        netip.Addr
	method, host, path, agent string
}

// holds compares like Fugu does for a path without tricks.
func (s fuguSeen) holds(c FuguCondition) bool {
	sent, value := map[string]string{"method": s.method, "host": s.host, "path": s.path, "user_agent": s.agent}[c.Field], c.Value
	if c.Field == "host" || c.Field == "user_agent" {
		sent, value = strings.ToLower(sent), strings.ToLower(value)
	}
	switch c.Is {
	case "contains":
		return strings.Contains(sent, value)
	case "below":
		return sent == value || strings.HasPrefix(sent, strings.TrimRight(value, "/")+"/")
	}
	return sent == value
}

// fuguDecidesOn returns the rule that decides about one request.
func fuguDecidesOn(rules []FuguRule, serviceID string, seen fuguSeen) *FuguRule {
	ip := seen.ip
	var geo *fuguGeo
	holds := func(group []FuguCondition) bool {
		return !slices.ContainsFunc(group, func(c FuguCondition) bool {
			switch {
			case c.Field != "ip" && seen.method == "":
				return true // it depends on the request
			case c.Field != "ip":
				return seen.holds(c) == c.Not
			case c.geo():
				return !geo.holds(c, ip)
			}
			return fuguCovers(fuguNetworks([]string{c.Value}), ip) == c.Not
		})
	}
	for i, r := range rules {
		geo = r.geo
		if r.Enabled && (r.Until == nil || r.Until.After(time.Now())) && (r.ServiceID == "" || r.ServiceID == serviceID) &&
			slices.ContainsFunc(r.Any, holds) {
			return &rules[i]
		}
	}
	return nil
}

// fuguLetsIn says whether a rule lets an address in, whatever it sends.
func fuguLetsIn(rules []FuguRule, serviceID string, ip netip.Addr) bool {
	r := fuguDecides(rules, serviceID, ip)
	return r != nil && r.Action != "deny"
}

// FuguRules returns the rules that count now or are switched off, in the order Fugu reads them.
func (o *Orchestrator) FuguRules(ctx context.Context) ([]FuguRule, error) {
	return o.fuguRulesAt(ctx, time.Now())
}

// fuguRulesAt also returns those that ended after a time.
func (o *Orchestrator) fuguRulesAt(ctx context.Context, at time.Time) ([]FuguRule, error) {
	geo, err := o.fuguGeo(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := o.db.QueryContext(ctx, `SELECT id, name, action, enabled, COALESCE(service_id, ''), conditions, since, until
		FROM fugu_rules WHERE until = 0 OR until > ? ORDER BY position, id`, at.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FuguRule{}
	for rows.Next() {
		r := FuguRule{geo: geo}
		var conditions string
		var since, until int64
		if err := rows.Scan(&r.ID, &r.Name, &r.Action, &r.Enabled, &r.ServiceID, &conditions, &since, &until); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(conditions), &r.Any); err != nil {
			return nil, err
		}
		r.Since = time.UnixMilli(since).UTC()
		if until != 0 {
			end := time.UnixMilli(until).UTC()
			r.Until = &end
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DescribeFuguRules says what the rules did so far, and why some deny rules refuse nothing.
func (o *Orchestrator) DescribeFuguRules(ctx context.Context, rules []FuguRule) error {
	for i, r := range rules {
		var last int64
		if err := o.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(count), 0), COALESCE(MAX(last_at), 0) FROM fugu_rule_matches WHERE rule_id = ?", r.ID).
			Scan(&rules[i].Matches, &last); err != nil {
			return err
		}
		if last > 0 {
			at := time.UnixMilli(last).UTC()
			rules[i].LastMatch = &at
		}
		if !r.Enabled || r.Action != "deny" {
			continue
		}
		if !slices.ContainsFunc(r.Any, r.geo.has) {
			rules[i].Idle = "countries and networks need an active license of Tako Pro."
			if r.geo != nil {
				rules[i].Idle = geoip.ErrNoDatabase.Error() + "."
			}
			continue
		}
		var err error
		if rules[i].Idle, err = o.whyIdle(ctx, r.ServiceID); err != nil {
			return err
		}
	}
	return nil
}

func (o *Orchestrator) whyIdle(ctx context.Context, serviceID string) (string, error) {
	if serviceID == "" {
		var some bool
		err := o.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM services s JOIN service_fugu f ON f.service_id = s.id
			JOIN node_fugu n ON n.node_id = s.node_id WHERE f.settings ->> '$.mode' = 'block')`).Scan(&some)
		if err != nil || some {
			return "", err
		}
		return "no service is in Block mode.", nil
	}
	srv, err := o.queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		return "", err
	}
	node, err := o.FuguNode(ctx, srv.NodeID)
	if err != nil {
		return "", err
	}
	settings, _, err := o.FuguSettings(ctx, serviceID)
	switch {
	case err != nil:
		return "", err
	case !node.Installed:
		return "Fugu is not installed on the node of this service.", nil
	case settings.Mode == "off":
		return "Fugu is off for this service.", nil
	case settings.Mode == "monitor":
		return "this service is in Monitor mode.", nil
	}
	return "", nil
}

// addFuguMatches adds a report of Fugu. One that comes twice counts once.
func addFuguMatches(ctx context.Context, tx *sql.Tx, nodeID string, l fuguLine) error {
	for id, count := range l.Matches {
		if _, err := tx.ExecContext(ctx, `INSERT INTO fugu_rule_matches (rule_id, node_id, count, last_at)
			SELECT id, ?2, ?3, ?4 FROM fugu_rules WHERE id = ?1
			ON CONFLICT (rule_id, node_id) DO UPDATE SET count = count + excluded.count, last_at = excluded.last_at
			WHERE excluded.last_at > last_at`, id, nodeID, count, l.TS.UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// FuguServiceMode is what the list of all services shows.
type FuguServiceMode struct {
	ServiceID string `json:"serviceId"`
	Mode      string `json:"mode"`
	// Installed says whether the node of the service has Fugu. Without it, the mode has no effect.
	Installed bool `json:"installed"`
	// Attacks are of the last 24 hours.
	Attacks int `json:"attacks"`
	// LastAttack is missing when no kept event is one.
	LastAttack *time.Time `json:"lastAttack,omitempty"`
}

// fuguIsAttack leaves out the requests that a rule of the operator denied, and the event of a ban,
// which follows that of an attack.
const fuguIsAttack = "e.action IN ('blocked', 'would_block') AND e.attack NOT LIKE 'fugu:%'"

// FuguServiceModes returns the services that can have web requests.
func (o *Orchestrator) FuguServiceModes(ctx context.Context) ([]FuguServiceMode, error) {
	rows, err := o.db.QueryContext(ctx, `SELECT s.id, COALESCE(f.settings ->> '$.mode', 'off'), n.node_id IS NOT NULL,
		(SELECT COUNT(*) FROM fugu_events e WHERE e.service_id = s.id AND e.at >= ? AND `+fuguIsAttack+`),
		(SELECT e.at FROM fugu_events e WHERE e.service_id = s.id AND `+fuguIsAttack+` ORDER BY e.seq DESC LIMIT 1)
		FROM services s LEFT JOIN service_fugu f ON f.service_id = s.id LEFT JOIN node_fugu n ON n.node_id = s.node_id
		WHERE s.type != 'database' ORDER BY s.name, s.id`, time.Now().Add(-24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FuguServiceMode{}
	for rows.Next() {
		var m FuguServiceMode
		var last sql.NullInt64
		if err := rows.Scan(&m.ServiceID, &m.Mode, &m.Installed, &m.Attacks, &last); err != nil {
			return nil, err
		}
		if last.Valid {
			at := time.UnixMilli(last.Int64).UTC()
			m.LastAttack = &at
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// FuguRuleChange is a rule as an operator wants it.
type FuguRuleChange struct {
	FuguRule
	// Minutes until it ends, 0 for good. Without it, the end stays as it is.
	Minutes *int
	// Position counts from 0. Without it, the rule stays where it is, and a new one comes last.
	Position *int
}

// SaveFuguRule adds a rule without an id, or changes the one with it. own is the address of who asks.
// It returns false when there is no such rule.
func (o *Orchestrator) SaveFuguRule(ctx context.Context, in FuguRuleChange, own string) (id string, found bool, err error) {
	if err := in.check(); err != nil {
		return "", true, ErrFuguBan(err.Error())
	}
	if in.Minutes != nil && (*in.Minutes < 0 || *in.Minutes > int(FuguMaxBan/time.Minute)) {
		return "", true, ErrFuguBan(fmt.Sprintf("a rule ends after up to %d days, or never", FuguMaxBan/(24*time.Hour)))
	}
	if in.ServiceID != "" {
		if _, err := o.queries.GetServiceByID(ctx, in.ServiceID); errors.Is(err, sql.ErrNoRows) {
			return "", true, ErrFuguBan("this service is gone")
		} else if err != nil {
			return "", false, err
		}
	}
	o.fuguRulesMu.Lock()
	defer o.fuguRulesMu.Unlock()
	rules, err := o.FuguRules(ctx)
	if err != nil {
		return "", false, err
	}
	rule := in.FuguRule
	at := slices.IndexFunc(rules, func(r FuguRule) bool { return r.ID == in.ID })
	rule.Until = nil
	switch {
	case in.ID != "" && at < 0:
		return "", false, nil
	case in.ID == "" && len(rules) >= fuguMaxRules:
		return "", true, ErrFuguBan(fmt.Sprintf("there are %d rules already, which is the most", fuguMaxRules))
	case in.ID == "":
		rule.ID, at = rand.Text(), len(rules)
	default:
		rule.Until = rules[at].Until
		rules = slices.Delete(rules, at, at+1)
	}
	rule.Since = time.Now()
	if in.Minutes != nil {
		rule.Until = nil
		if *in.Minutes > 0 {
			end := rule.Since.Add(time.Duration(*in.Minutes) * time.Minute)
			rule.Until = &end
		}
	}
	if in.Position != nil {
		at = min(max(*in.Position, 0), len(rules))
	}
	if rule.Enabled {
		if rule.geo, err = o.fuguGeo(ctx); err != nil {
			return "", false, err
		}
		if err := rule.mayLookUp(rules); err != nil {
			return "", true, err
		}
	}
	rules = slices.Insert(rules, at, rule)
	if err := o.mayRefuse(ctx, rules, rule, own); err != nil {
		return "", true, err
	}
	conditions, err := json.Marshal(rule.Any)
	if err != nil {
		return "", false, err
	}
	until := int64(0)
	if rule.Until != nil {
		until = rule.Until.UnixMilli()
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO fugu_rules (id, position, name, action, enabled, service_id, conditions, since, until)
		VALUES (?, 0, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, action = excluded.action, enabled = excluded.enabled,
			service_id = excluded.service_id, conditions = excluded.conditions, since = excluded.since, until = excluded.until`,
		rule.ID, rule.Name, rule.Action, rule.Enabled, rule.ServiceID, string(conditions), rule.Since.UnixMilli(), until); err != nil {
		return "", false, err
	}
	if err := placeFuguRules(ctx, tx, rules); err != nil {
		return "", false, err
	}
	return rule.ID, true, tx.Commit()
}

func placeFuguRules(ctx context.Context, tx *sql.Tx, rules []FuguRule) error {
	for i, r := range rules {
		if _, err := tx.ExecContext(ctx, "UPDATE fugu_rules SET position = ? WHERE id = ?", i, r.ID); err != nil {
			return err
		}
	}
	return nil
}

// ErrFuguRulesChanged is returned for an order that was made from an older list.
var ErrFuguRulesChanged = errors.New("the rules changed in the meantime. Look at the list and try again")

// OrderFuguRules puts all rules in a new order. from is the order that the operator saw, and own the
// address of who asks.
func (o *Orchestrator) OrderFuguRules(ctx context.Context, from, to []string, own string) error {
	o.fuguRulesMu.Lock()
	defer o.fuguRulesMu.Unlock()
	before, err := o.FuguRules(ctx)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(before, from, func(r FuguRule, id string) bool { return r.ID == id }) {
		return ErrFuguRulesChanged
	}
	if !slices.Equal(slices.Sorted(slices.Values(from)), slices.Sorted(slices.Values(to))) {
		return ErrFuguBan("the new order must name every rule once")
	}
	after := make([]FuguRule, len(to))
	for i, id := range to {
		after[i] = before[slices.Index(from, id)]
	}
	for _, r := range after {
		// One that refused the address before the move may go on.
		if err := o.mayRefuse(ctx, after, r, own); err != nil && o.mayRefuse(ctx, before, r, own) == nil {
			return err
		}
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := placeFuguRules(ctx, tx, after); err != nil {
		return err
	}
	return tx.Commit()
}

// mayRefuse stops a rule that would shut out who saves it, or a node from all services.
func (o *Orchestrator) mayRefuse(ctx context.Context, rules []FuguRule, rule FuguRule, own string) error {
	if rule.Action != "deny" {
		return nil
	}
	hits := func(text string) bool {
		ip, err := netip.ParseAddr(text)
		if err != nil {
			return false
		}
		r := fuguDecides(rules, rule.ServiceID, ip.Unmap())
		return r != nil && r.ID == rule.ID
	}
	if hits(own) {
		return ErrFuguBan(fmt.Sprintf("this includes your own address, %s. Put a rule that allows it first", own))
	}
	if rule.ServiceID != "" {
		return nil
	}
	nodes, err := o.queries.ListNodes(ctx)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		for _, address := range []string{n.IpAddress, n.PublicIp} {
			if hits(address) {
				return ErrFuguBan(fmt.Sprintf("this includes the address of node %s, %s. Put a rule that allows it first", n.Name, address))
			}
		}
	}
	return nil
}

// RemoveFuguRule returns false when there was no such rule.
func (o *Orchestrator) RemoveFuguRule(ctx context.Context, id string) (bool, error) {
	res, err := o.db.ExecContext(ctx, "DELETE FROM fugu_rules WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// fuguPolicyRule is a rule in the policy.
type fuguPolicyRule struct {
	ID      string                  `json:"id"`
	Action  string                  `json:"action"`
	Service string                  `json:"service,omitempty"`
	Until   int64                   `json:"until,omitempty"` // in seconds
	Any     [][]fuguPolicyCondition `json:"any"`
}

// fuguPolicyCondition holds when one of its values fits, or none of them with Not.
type fuguPolicyCondition struct {
	Field  string   `json:"field"`
	Is     string   `json:"is"`
	Not    bool     `json:"not,omitempty"`
	Values []string `json:"values"`
}

// addFuguRules adds the rules for the services of a node.
func (o *Orchestrator) addFuguRules(ctx context.Context, nodeID string, policy *fuguPolicy) error {
	rules, err := o.FuguRules(ctx)
	if err != nil {
		return err
	}
	rows, err := o.db.QueryContext(ctx, "SELECT s.id, s.slug FROM services s WHERE "+fuguOnNode, nodeID)
	if err != nil {
		return err
	}
	defer rows.Close()
	slugs := map[string]string{"": ""}
	for rows.Next() {
		var id, slug string
		if err := rows.Scan(&id, &slug); err != nil {
			return err
		}
		slugs[id] = slug
	}
	for _, r := range rules {
		slug, here := slugs[r.ServiceID]
		if !r.Enabled || !here {
			continue
		}
		out := fuguPolicyRule{ID: r.ID, Action: r.Action, Service: slug}
		for _, group := range r.Any {
			all := []fuguPolicyCondition{}
			if !r.geo.has(group) {
				continue
			}
			for _, c := range group {
				if c.geo() {
					condition, err := r.geo.lists(c, policy)
					if err != nil {
						return err
					}
					all = append(all, condition)
					continue
				}
				condition := fuguPolicyCondition{Field: c.Field, Is: c.Is, Not: c.Not, Values: []string{c.Value}}
				if c.Field == "ip" {
					condition.Is = "in"
				}
				all = append(all, condition)
			}
			out.Any = append(out.Any, all)
		}
		if len(out.Any) == 0 {
			continue
		}
		if r.Until != nil {
			out.Until = (r.Until.UnixMilli() + 999) / 1000
		}
		policy.Rules = append(policy.Rules, out)
	}
	return rows.Err()
}
