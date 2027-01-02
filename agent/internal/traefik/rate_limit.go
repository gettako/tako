package traefik

import (
	"fmt"
	"strings"
)

// RateLimit is how many requests one address may send. The zero value does not limit.
type RateLimit struct {
	Average int `json:"average"` // per second
	Burst   int `json:"burst"`   // at once
}

func (l RateLimit) on() bool { return l.Average > 0 }

// proxied matches a request from a proxy that traefik.yml trusts: Traefik removes the header from all
// others.
const proxied = "HeaderRegexp(`X-Forwarded-For`, `.`)"

// routes gives requests through a trusted proxy a router of their own, because Traefik cannot count
// them and those of direct visitors by the right address in one limit.
func (l RateLimit) routes(routes []lockedRoute) []lockedRoute {
	if !l.on() {
		return routes
	}
	var out []lockedRoute
	for _, r := range routes {
		rule := "(" + r.rule + ") && "
		out = append(out,
			lockedRoute{suffix: r.suffix, rule: rule + "!" + proxied, middlewares: r.middlewares},
			lockedRoute{suffix: r.suffix + "-proxied", rule: rule + proxied, middlewares: r.middlewares, proxied: true})
	}
	return out
}

// middlewares puts the limit ahead of the others, so that it also slows down guessing a password.
func (l RateLimit) middlewares(configName string, proxied bool, others []string) []string {
	if !l.on() {
		return others
	}
	limit := configName + "_limit"
	if proxied {
		limit += "_proxied"
	}
	return append([]string{configName + "_limited", configName + "_limit_page", limit}, others...)
}

// write defines the middlewares. Direct visitors count by the address that is connected to Traefik,
// the others by the last one in X-Forwarded-For. The proxy added that, and a visitor can only forge
// those before it. A 429 of the service itself gets the page as well: Traefik cannot tell the two
// apart.
func (l RateLimit) write(b *strings.Builder, configName string) {
	if !l.on() {
		return
	}
	fmt.Fprintf(b, `    %[1]s_limited:
      headers:
        customRequestHeaders:
          %[2]s: rate_limited
    %[1]s_limit_page:
      errors:
        status:
          - "429"
        service: %[1]s_page
        query: /
`, configName, PlaceholderStateHeader)
	for _, v := range [][2]string{{"_limit", ""}, {"_limit_proxied", "            depth: 1\n"}} {
		fmt.Fprintf(b, `    %s%s:
      rateLimit:
        average: %d
        period: 1s
        burst: %d
        sourceCriterion:
          ipStrategy:
%s            ipv6Subnet: 64
`, configName, v[0], l.Average, max(l.Burst, 1), v[1])
	}
}
