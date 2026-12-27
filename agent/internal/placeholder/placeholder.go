// Package placeholder serves the page a domain shows when Tako answers instead of a service. The
// status is never 200, so search engines do not index it and monitors do not read the domain as
// healthy, and it names only the requested domain.
package placeholder

import (
	_ "embed"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// stateHeader is set by Traefik on every request to the page, replacing what a client sent.
const stateHeader = "X-Tako-Placeholder"

// retryAfterSeconds tells clients when to ask again.
const retryAfterSeconds = "60"

var hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

// pageHTML is built by page/build.sh.
//
//go:embed page.html
var pageHTML string

type text struct {
	status      int
	title, hint string
}

var states = map[string]text{
	"unknown_domain": {http.StatusNotFound, "This domain is not in use", "It points to this server, but no site here uses it."},
	"undeployed":     {http.StatusServiceUnavailable, "Nothing is here yet", "This domain is ready, but no site has been deployed to it."},
	"deploying":      {http.StatusServiceUnavailable, "This site is being deployed", "Try again in a few minutes."},
	"stopped":        {http.StatusServiceUnavailable, "This site has been stopped", "Its owner has switched it off."},
	"maintenance":    {http.StatusServiceUnavailable, "This site is under maintenance", "Try again later."},
	"rate_limited":   {http.StatusTooManyRequests, "Too many requests", "Wait a moment, then try again."},
	"password":       {http.StatusUnauthorized, "This site needs a password", "Reload the page to enter it."},
}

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
	state := r.Header.Get(stateHeader)
	page, ok := states[state]
	if !ok {
		state = "undeployed"
		page = states[state]
	}
	h := w.Header()
	switch page.status {
	case http.StatusServiceUnavailable:
		h.Set("Retry-After", retryAfterSeconds)
	case http.StatusTooManyRequests:
		h.Set("Retry-After", "1")
	}
	// Whom the limit counted, and when: what an owner needs to find it.
	ip, at := "", ""
	if page.status == http.StatusTooManyRequests {
		if addr, err := netip.ParseAddr(r.Header.Get("X-Real-Ip")); err == nil && addr.Zone() == "" {
			ip = addr.String()
		}
		domain, at = "", time.Now().UTC().Format(time.RFC3339)
	}
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")

	if wantsJSON(r.Header.Get("Accept")) {
		h.Set("Content-Type", "application/json")
		w.WriteHeader(page.status)
		if r.Method != http.MethodHead {
			_ = json.NewEncoder(w).Encode(struct {
				Status int    `json:"status"`
				State  string `json:"state"`
				Error  string `json:"error"`
				Domain string `json:"domain,omitempty"`
				IP     string `json:"ip,omitempty"`
				Time   string `json:"time,omitempty"`
			}{page.status, state, page.title + ". " + page.hint, domain, ip, at})
		}
		return
	}

	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; font-src data:")
	w.WriteHeader(page.status)
	if r.Method == http.MethodHead {
		return
	}
	// hostPattern leaves nothing in the domain that would need escaping.
	rows := "<div><dt>Status</dt><dd>" + strconv.Itoa(page.status) + "</dd></div>"
	if domain != "" {
		rows += "<div><dt>Domain</dt><dd>" + domain + "</dd></div>"
	}
	if ip != "" {
		rows += "<div><dt>Your IP</dt><dd>" + ip + "</dd></div>"
	}
	if at != "" {
		rows += "<div><dt>Time</dt><dd>" + at + "</dd></div>"
	}
	out := pageHTML
	if p.hideBrand.Load() {
		before, rest, _ := strings.Cut(out, "<!--credit-->")
		_, after, _ := strings.Cut(rest, "<!--/credit-->")
		out = before + after
	}
	_, _ = strings.NewReplacer("{title}", page.title, "{hint}", page.hint, "{rows}", rows).WriteString(w, out)
}
