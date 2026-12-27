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

// middlewares puts the limit ahead of the others, so that it also slows down guessing a password.
func (l RateLimit) middlewares(configName string, others []string) []string {
	if !l.on() {
		return others
	}
	return append([]string{configName + "_limited", configName + "_limit_page", configName + "_limit"}, others...)
}

// write defines the middlewares. Traefik counts by the address that is connected to it. A 429 of the
// service itself gets the page as well: Traefik cannot tell the two apart.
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
    %[1]s_limit:
      rateLimit:
        average: %[3]d
        period: 1s
        burst: %[4]d
        sourceCriterion:
          ipStrategy:
            ipv6Subnet: 64
`, configName, PlaceholderStateHeader, l.Average, max(l.Burst, 1))
}
