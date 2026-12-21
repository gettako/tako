// Package placeholder serves the page a domain shows while nothing is behind it: attached but
// not deployed yet, or stopped by the operator. It answers 503, never 200, so search engines do
// not index it and monitors do not read the domain as healthy, and it names only the requested
// domain.
package placeholder

import (
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
)

// retryAfterSeconds tells clients when to ask again.
const retryAfterSeconds = "60"

var hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

// Page is the placeholder handler.
type Page struct {
	hideBrand atomic.Bool
}

// New returns a Page with the small Tako credit shown.
func New() *Page { return &Page{} }

// SetBranding turns the Tako credit on or off, for white-label installs.
func (p *Page) SetBranding(on bool) { p.hideBrand.Store(!on) }

// requestedDomain is the Host header without its port, or "" when it is not a plain hostname.
func requestedDomain(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	if hostPattern.MatchString(h) {
		return h
	}
	return ""
}

// wantsJSON is true when the client asks for JSON ahead of HTML.
func wantsJSON(accept string) bool {
	j := strings.Index(accept, "application/json")
	if j < 0 {
		return false
	}
	h := strings.Index(accept, "text/html")
	return h < 0 || j < h
}

func (p *Page) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	domain := requestedDomain(r.Host)
	h := w.Header()
	h.Set("Retry-After", retryAfterSeconds)
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")

	if wantsJSON(r.Header.Get("Accept")) {
		h.Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		if r.Method != http.MethodHead {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error":  "Nothing is serving this domain right now.",
				"domain": domain,
			})
		}
		return
	}

	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(http.StatusServiceUnavailable)
	if r.Method == http.MethodHead {
		return
	}
	shown := "This domain"
	if domain != "" {
		shown = domain
	}
	brand := ""
	if !p.hideBrand.Load() {
		brand = `<footer>Tako</footer>`
	}
	_, _ = fmt.Fprintf(w, pageHTML, html.EscapeString(shown), html.EscapeString(shown), brand)
}

const pageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>%s is not available</title>
<style>
:root{color-scheme:light dark}
body{margin:0;min-height:100vh;display:grid;place-items:center;font:16px/1.5 system-ui,sans-serif;background:#fff;color:#171412}
@media(prefers-color-scheme:dark){body{background:#020617;color:#f1f5f9}}
main{padding:24px;max-width:32rem}
h1{font-size:1.25rem;margin:0 0 .5rem}
p{margin:0;opacity:.75}
footer{margin-top:2rem;font-size:.75rem;opacity:.5}
</style></head><body><main>
<h1>%s is not available right now</h1>
<p>Nothing is serving this domain at the moment. Try again in a little while.</p>
%s
</main></body></html>
`
