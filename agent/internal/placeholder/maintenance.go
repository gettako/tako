package placeholder

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const MaintenanceGatePath = "/__tako_maintenance/"
const maintenanceEntry = "/.tako/bypass"
const MaintenanceLinkHeader = "X-Tako-Maintenance-Link"
const maintenanceCookiePrefix = "__Host-tako-maintenance-"

// maintenanceExchange also takes the links of before /.tako/bypass, which lived for six hours.
const maintenanceExchange = `(() => {
  const credential = location.hash.replace(/^#(tako-maintenance=)?/, "");
  const clean = location.pathname.replace(/\/\.tako\/bypass$/, "") || "/";
  history.replaceState(null, "", clean);
  fetch(clean, {
    method: "POST",
    headers: { "X-Tako-Maintenance-Link": credential },
    redirect: "manual",
  }).then(response => {
    if (response.type === "opaqueredirect") location.replace(clean);
    else document.querySelector("p").textContent = "This link could not be opened. Ask an admin for a new link.";
  }).catch(() => {
    document.querySelector("p").textContent = "The service could not be reached. Open the link again to retry.";
  });
})();`

// The token of a link, or the signed value of the cookie and of older links.
var maintenanceCredential = regexp.MustCompile(`^([A-Za-z0-9_-]{22}|[a-f0-9]{32}\.[A-Za-z0-9_-]{43})$`)
var maintenanceSlug = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

type CheckMaintenanceAccess func(ctx context.Context, service, host, credential string, redeem bool) (cookie string, expires time.Time, err error)

func (p *Page) WithMaintenanceAccess(check CheckMaintenanceAccess) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service, gate := strings.CutPrefix(r.URL.Path, MaintenanceGatePath)
		if !gate {
			p.ServeHTTP(w, r)
			return
		}
		p.checkMaintenance(w, r, service, check)
	})
}

func (p *Page) checkMaintenance(w http.ResponseWriter, r *http.Request, service string, check CheckMaintenanceAccess) {
	host := requestedDomain(r.Header.Get("X-Forwarded-Host"))
	uri, err := url.ParseRequestURI(r.Header.Get("X-Forwarded-Uri"))
	if err != nil || uri.IsAbs() || host == "" || r.Header.Get("X-Forwarded-Proto") != "https" ||
		!maintenanceSlug.MatchString(service) || !strings.HasPrefix(uri.Path, "/") || strings.HasPrefix(uri.Path, "//") {
		p.maintenancePage(w, r, host)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	method := r.Header.Get("X-Forwarded-Method")
	if method == http.MethodGet && (strings.HasSuffix(uri.Path, maintenanceEntry) || uri.Query().Get("tako-maintenance") == "1") {
		sum := sha256.Sum256([]byte(maintenanceExchange))
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; connect-src 'self'; script-src 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "<!doctype html><html lang=\"en\"><title>Maintenance preview</title><h1>Maintenance preview</h1><p>Opening the maintenance link…</p><script>"+maintenanceExchange+"</script></html>")
		return
	}
	name := maintenanceCookiePrefix + service
	credential := r.Header.Get(MaintenanceLinkHeader)
	redeem := credential != ""
	if redeem {
		if method != http.MethodPost || r.Header.Get("Origin") != "https://"+host {
			p.maintenancePage(w, r, host)
			return
		}
	} else if cookie, err := r.Cookie(name); err == nil {
		credential = cookie.Value
	}
	if !maintenanceCredential.MatchString(credential) {
		p.maintenancePage(w, r, host)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	cookie, expires, err := check(ctx, service, host, credential, redeem)
	if err != nil || cookie == "" || !expires.After(time.Now()) {
		p.maintenancePage(w, r, host)
		return
	}
	if redeem {
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: cookie, Path: "/", Expires: expires, Secure: true,
			HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
		w.Header().Set("Location", uri.EscapedPath())
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	var keep []string
	for _, c := range r.Cookies() {
		if !strings.HasPrefix(c.Name, maintenanceCookiePrefix) {
			keep = append(keep, c.String())
		}
	}
	if len(keep) != 0 {
		w.Header().Set("Cookie", strings.Join(keep, "; "))
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *Page) maintenancePage(w http.ResponseWriter, r *http.Request, host string) {
	r = r.Clone(r.Context())
	r.Host = host
	r.Header.Set(stateHeader, "maintenance")
	p.ServeHTTP(w, r)
}
