package api

import (
	"net/http"
	"os"
	"strings"
)

// corsOrigins reads TAKO_CORS_ORIGINS, a comma-separated list of exact origins. "*" allows every
// origin, without credentials. Empty allows none: the console proxies the API on its own origin.
func corsOrigins() (allowed map[string]struct{}, allowAll bool) {
	raw := strings.TrimSpace(os.Getenv("TAKO_CORS_ORIGINS"))
	if raw == "*" {
		return nil, true
	}
	allowed = make(map[string]struct{})
	for part := range strings.SplitSeq(raw, ",") {
		if origin := strings.TrimSpace(part); origin != "" {
			allowed[origin] = struct{}{}
		}
	}
	return allowed, false
}

// corsMiddleware lets pages of the configured origins call the API directly.
func corsMiddleware(next http.Handler) http.Handler {
	allowed, allowAll := corsOrigins()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if _, ok := allowed[origin]; ok || allowAll {
				if allowAll {
					w.Header().Set("Access-Control-Allow-Origin", "*")
				} else {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				}
				w.Header().Add("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, X-Requested-With")
				w.Header().Set("Access-Control-Expose-Headers", warningHeader)
				w.Header().Set("Access-Control-Max-Age", "600")
			}
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}
