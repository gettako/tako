package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"gettako.dev/tako/internal/geoip"
)

// Fugu knows nothing of countries: Tako sends the addresses of each one that a rule names. These rules
// are a part of Tako Pro. Without a licence they stay here and count for nothing.

// fuguGeo has the database for each of the two conditions. A nil Reader is a missing database.
type fuguGeo struct {
	country, asn *geoip.Reader
}

// fuguMaxLists is how much text the lists of all rules may have. An agent takes up to 4 MB at once.
const fuguMaxLists = 3_000_000

// SetFuguGeo gives the rules their databases. Either may be nil.
func (o *Orchestrator) SetFuguGeo(countries, networks *geoip.Reader) {
	o.geo.Store(&fuguGeo{country: countries, asn: networks})
}

// fuguGeo returns nil without a licence.
func (o *Orchestrator) fuguGeo(ctx context.Context) (*fuguGeo, error) {
	has, err := o.hasTakoPro(ctx)
	if err != nil || !has {
		return nil, err
	}
	if g := o.geo.Load(); g != nil {
		return g, nil
	}
	return &fuguGeo{}, nil
}

// has says whether all conditions of a group can count now.
func (g *fuguGeo) has(group []FuguCondition) bool {
	return !slices.ContainsFunc(group, func(c FuguCondition) bool { return c.geo() && (g == nil || g.of(c) == nil) })
}

func (g *fuguGeo) of(c FuguCondition) *geoip.Reader {
	if c.Is == "country" {
		return g.country
	}
	return g.asn
}

// geo says whether the condition is on a country or a network.
func (c FuguCondition) geo() bool { return c.Is == "country" || c.Is == "asn" }

func (c *FuguCondition) checkGeo() error {
	var codes []string
	for text := range strings.SplitSeq(strings.ToUpper(c.Value), ",") {
		code := strings.TrimSpace(text)
		if c.Is == "country" {
			if len(code) != 2 || strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
				return fmt.Errorf("country %q must look like ID", code)
			}
		} else {
			number, err := strconv.ParseUint(strings.TrimPrefix(code, "AS"), 10, 32)
			if err != nil || number == 0 {
				return fmt.Errorf("network %q must look like AS64500", code)
			}
			code = strconv.FormatUint(number, 10)
		}
		codes = append(codes, code)
	}
	slices.Sort(codes)
	codes = slices.Compact(codes)
	if len(codes) > 250 {
		return errors.New("a condition takes up to 250 countries or networks")
	}
	c.Value = strings.Join(codes, ",")
	return nil
}

// holds never holds for an address that the database does not know.
func (g *fuguGeo) holds(c FuguCondition, ip netip.Addr) bool {
	if g == nil {
		return false
	}
	code := g.of(c).Code(ip.String())
	return code != geoip.Unknown && slices.Contains(strings.Split(c.Value, ","), code) != c.Not
}

// lists adds the addresses of a condition to a policy, and returns what Fugu makes of it.
func (g *fuguGeo) lists(c FuguCondition, policy *fuguPolicy) (fuguPolicyCondition, error) {
	out := fuguPolicyCondition{Field: "ip", Is: "list", Not: c.Not}
	codes := strings.Split(c.Value, ",")
	if c.Not {
		codes = append(codes, geoip.Unknown) // nobody is refused because the database has a gap
	}
	lists, err := g.of(c).Ranges(codes...)
	if err != nil {
		return out, err
	}
	if policy.Lists == nil {
		policy.Lists = map[string]string{}
	}
	for _, code := range codes {
		name := c.Is + ":" + code
		policy.Lists[name] = lists[code]
		out.Values = append(out.Values, name)
	}
	return out, nil
}

// mayLookUp refuses a rule whose lists are missing here, unknown, or too long with those of the others.
func (r FuguRule) mayLookUp(others []FuguRule) error {
	all := fuguPolicy{}
	for _, other := range append(slices.Clone(others), r) {
		for _, c := range slices.Concat(other.Any...) {
			if !c.geo() || !other.Enabled {
				continue
			}
			if r.geo == nil {
				if other.ID == r.ID {
					return ErrFuguBan("a rule on countries or networks needs an active licence of Tako Pro")
				}
				continue
			}
			condition, err := r.geo.lists(c, &all)
			if err != nil {
				return ErrFuguBan(err.Error())
			}
			for i, name := range condition.Values {
				if other.ID == r.ID && all.Lists[name] == geoip.Nobody {
					return ErrFuguBan(fmt.Sprintf("the database has no address of %s", strings.Split(c.Value, ",")[i]))
				}
			}
		}
	}
	size := 0
	for _, list := range all.Lists {
		size += len(list)
	}
	if size > fuguMaxLists {
		return ErrFuguBan("the rules have too many addresses. Name fewer countries, or those that may come in")
	}
	return nil
}
