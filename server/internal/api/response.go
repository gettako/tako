package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

var serviceSlugRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// isValidSlug reports whether a slug is lowercase alphanumeric with optional inner hyphens (1..63 chars).
func isValidSlug(slug string) bool {
	return len(slug) >= 1 && len(slug) <= 63 && serviceSlugRegex.MatchString(slug)
}

// isValidServiceDomain validates a domain hostname strictly (no schemes, paths, spaces, or ports).
func isValidServiceDomain(domain string) bool {
	if domain == "" || strings.ContainsAny(domain, " \t\r\n/:@") {
		return false
	}
	return isValidDomain(domain)
}

// isSQLiteUniqueErr reports whether err is a SQLite UNIQUE constraint violation.
func isSQLiteUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "constraint failed: UNIQUE")
}

// allowedSettingKeys defines the explicit allowlist of setting keys writable via the settings API.
var allowedSettingKeys = map[string]bool{
	"platform_settings":        true,
	"domain_settings":          true,
	"s3_buckets":               true,
	"backup_schedule":          true,
	"git_providers":            true,
	"synced_repos":             true,
	"github_app_config":        true,
	"user_invites":             true,
	"user_profile_extra":       true,
	"preview_retention":        true,
	"cluster_backup_snapshots": true,
	"notifications":            true,
	"network_settings":         true,
	"live_map_settings":        true,
}

// RespondJSON writes a standardized JSON response with status code.
func RespondJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

// RespondError writes a standardized error JSON payload {"error": message, "status": status}.
func RespondError(w http.ResponseWriter, status int, message string) {
	RespondJSON(w, status, map[string]any{
		"error":  message,
		"status": status,
	})
}

// RespondNoContent writes a 204 No Content status header.
func RespondNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// DecodeJSON decodes a request body into the target pointer.
func DecodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(target)
}
