package api

import (
	"log"
	"net/http"
	"strings"
)

const (
	// maxRequestBody fits the largest thing the console sends, a Compose or Traefik file.
	maxRequestBody = 4 << 20
	// maxWebhookBody is the largest payload GitHub delivers.
	maxWebhookBody = 25 << 20
)

// limitBody bounds what one request can make the server hold in memory.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxRequestBody)
		if r.URL.Path == githubWebhookPath {
			limit = maxWebhookBody
		}
		if r.ContentLength > limit {
			RespondError(w, http.StatusRequestEntityTooLarge, "the request body is too large")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// refuseOtherSites stops pages of other sites from acting with the session cookie. SameSite does not
// do that here: the applications Tako hosts often live on a neighbouring subdomain, which counts as
// the same site. Webhooks and scripts send neither Origin nor Sec-Fetch-Site and pass.
func refuseOtherSites(next http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	allowed, allowAll := corsOrigins()
	for origin := range allowed {
		if err := protection.AddTrustedOrigin(origin); err != nil {
			log.Printf("[tako-server] TAKO_CORS_ORIGINS: %v", err)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A page cannot set this header for another site without the server's CORS permission.
		if r.Header.Get("Authorization") != "" {
			next.ServeHTTP(w, r)
			return
		}
		if _, err := r.Cookie(sessionCookieName); err != nil && allowAll {
			next.ServeHTTP(w, r)
			return
		}
		check := *r
		// The console's proxy calls the server by an internal name.
		if host, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ","); host != "" {
			check.Host = strings.TrimSpace(host)
		}
		if protection.Check(&check) != nil {
			RespondError(w, http.StatusForbidden, "this request came from another site")
			return
		}
		next.ServeHTTP(w, r)
	})
}
