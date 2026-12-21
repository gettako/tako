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

// stateHeader is set by Traefik on every request to the page, replacing what a client sent.
const stateHeader = "X-Tako-Placeholder"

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

// statusLine is the one honest sentence for each state. It names nothing but the state.
func statusLine(state string) string {
	if state == "stopped" {
		return "This site has been stopped."
	}
	return "Nothing has been deployed here yet."
}

func (p *Page) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	domain := requestedDomain(r.Host)
	state := "undeployed"
	if r.Header.Get(stateHeader) == "stopped" {
		state = "stopped"
	}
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
				"error":  statusLine(state),
				"state":  state,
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
	mark, dot := markUndeployed, "#ff552e"
	if state == "stopped" {
		mark, dot = markStopped, "#a8a29e"
	}
	_, _ = pageTemplate.WriteString(w, map[string]string{
		"{{title}}":  html.EscapeString(shown),
		"{{domain}}": html.EscapeString(shown),
		"{{status}}": html.EscapeString(statusLine(state)),
		"{{dot}}":    dot,
		"{{mark}}":   mark,
		"{{brand}}":  brand,
	})
}

// The mark is the current Tako logo (the hexagon in docs/logo) drawn inline as a pale watermark.
// What the logo is missing says why the domain is empty: no centre square while nothing is
// deployed, a grey corner dot once the site has been stopped.
const markPath = `<path d="M183 22 345 108v172L183 375 23 285V108Zm0 0v168m0 10L23 288m160-88 162 85" fill="none" stroke="#ffe9e1" stroke-width="22" stroke-linejoin="round"/><circle cx="183" cy="22" r="24" fill="#ffe9e1"/><circle cx="23" cy="288" r="24" fill="#ffe9e1"/>`

const (
	markUndeployed = `<svg viewBox="0 0 370 400" aria-hidden="true">` + markPath + `<circle cx="343" cy="287" r="24" fill="#d1fae5"/></svg>`
	markStopped    = `<svg viewBox="0 0 370 400" aria-hidden="true">` + markPath + `<rect x="150" y="165" width="68" height="70" rx="10" fill="#ffe9e1"/><circle cx="343" cy="287" r="24" fill="#e7e5e4"/></svg>`
)

// pageTemplate is white on purpose: one look, no theme switching, no scripts, nothing to click.
type htmlTemplate string

func (t htmlTemplate) WriteString(w http.ResponseWriter, vars map[string]string) (int, error) {
	out := string(t)
	for k, v := range vars {
		out = strings.ReplaceAll(out, k, v)
	}
	return fmt.Fprint(w, out)
}

const pageTemplate htmlTemplate = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>{{title}}</title>
<style>
body{margin:0;min-height:100vh;display:grid;place-items:center;overflow:hidden;position:relative;background:#fff radial-gradient(#0000000f 1px,transparent 1.2px) 0 0/14px 14px;color:#1c1917;font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif}
body::before{content:"";position:fixed;left:0;top:0;width:100%;height:4px;background:#ff552e}
main{box-sizing:border-box;width:100%;max-width:38rem;padding:24px;position:relative;z-index:1}
h1{margin:0;font:500 clamp(1.25rem,5vw,1.75rem)/1.25 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;overflow-wrap:anywhere}
.chip{display:inline-flex;align-items:center;gap:8px;margin-top:16px;padding:5px 14px 5px 11px;border:1px solid #e7e5e4;border-radius:999px;background:#fff;font-size:.875rem;color:#44403c}
.chip i{flex:none;width:7px;height:7px;border-radius:50%;background:{{dot}}}
footer{margin-top:3rem;font-size:.75rem;color:#78716c}
svg{position:fixed;right:max(24px,3vw);bottom:-6vw;width:clamp(300px,38vw,760px);aspect-ratio:370/400;height:auto}
@media(max-width:560px){svg{display:none}}
</style></head><body>
{{mark}}
<main>
<h1>{{domain}}</h1>
<p class="chip"><i></i>{{status}}</p>
{{brand}}
</main></body></html>
`
