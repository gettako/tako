package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

var domainRegex = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$`)

// lookupDomainIPs resolves A/AAAA records for domain verification (overridable in tests).
var lookupDomainIPs = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

func isPublicIP(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsUnspecified()
}

func isNonLoopbackIP(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	return !ip.IsLoopback() && !ip.IsUnspecified()
}

func isPrivateOrLoopbackIP(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

var (
	dashedIPv4Regex = regexp.MustCompile(`(?:^|[.-])(\d{1,3})-(\d{1,3})-(\d{1,3})-(\d{1,3})$`)
	dottedIPv4Regex = regexp.MustCompile(`(?:^|\.)(\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3})$`)
)

// extractWildcardDNSIP extracts the IPv4 address embedded in an sslip.io or nip.io hostname.
func extractWildcardDNSIP(domain string) string {
	d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "*.")
	base := ""
	switch {
	case strings.HasSuffix(d, ".sslip.io"):
		base = strings.TrimSuffix(d, ".sslip.io")
	case strings.HasSuffix(d, ".nip.io"):
		base = strings.TrimSuffix(d, ".nip.io")
	default:
		return ""
	}
	if m := dashedIPv4Regex.FindStringSubmatch(base); len(m) == 5 {
		cand := fmt.Sprintf("%s.%s.%s.%s", m[1], m[2], m[3], m[4])
		if ip := net.ParseIP(cand); ip != nil && ip.To4() != nil {
			return ip.String()
		}
	}
	if m := dottedIPv4Regex.FindStringSubmatch(base); len(m) == 2 {
		if ip := net.ParseIP(m[1]); ip != nil && ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}

func clusterNodesHavePublicIP(nodes []db.Node) bool {
	for _, n := range nodes {
		if isPublicIP(n.PublicIp) || isPublicIP(n.IpAddress) {
			return true
		}
	}
	return false
}

// resolveExpectedNodeIP selects the expected IP for DNS verification from cluster nodes:
// 1. Online leader with a public IP
// 2. Any online node with a public IP
// 3. Offline leader or other node with a public IP
// 4. Online leader / online node / any node with a non-loopback private IP
// 5. Fallback to 127.0.0.1 only when no node has a non-loopback IP.
func resolveExpectedNodeIP(nodes []db.Node) string {
	pickPublic := func(candidates []db.Node) string {
		for _, n := range candidates {
			if pub := strings.TrimSpace(n.PublicIp); pub != "" && isPublicIP(pub) {
				return pub
			}
			if priv := strings.TrimSpace(n.IpAddress); priv != "" && isPublicIP(priv) {
				return priv
			}
		}
		return ""
	}
	pickNonLoopback := func(candidates []db.Node) string {
		for _, n := range candidates {
			if pub := strings.TrimSpace(n.PublicIp); pub != "" && isNonLoopbackIP(pub) {
				return pub
			}
		}
		for _, n := range candidates {
			if priv := strings.TrimSpace(n.IpAddress); priv != "" && isNonLoopbackIP(priv) {
				return priv
			}
		}
		return ""
	}

	var onlineLeaders, onlineNodes, offlineLeaders []db.Node
	for _, n := range nodes {
		isOnline := strings.EqualFold(strings.TrimSpace(n.Status), "online")
		isLeader := strings.EqualFold(strings.TrimSpace(n.Role), "leader")
		if isOnline {
			onlineNodes = append(onlineNodes, n)
			if isLeader {
				onlineLeaders = append(onlineLeaders, n)
			}
		} else if isLeader {
			offlineLeaders = append(offlineLeaders, n)
		}
	}

	for _, group := range [][]db.Node{onlineLeaders, onlineNodes, offlineLeaders, nodes} {
		if ip := pickPublic(group); ip != "" {
			return ip
		}
	}
	for _, group := range [][]db.Node{onlineLeaders, onlineNodes, offlineLeaders, nodes} {
		if ip := pickNonLoopback(group); ip != "" {
			return ip
		}
	}
	return "127.0.0.1"
}

// cleanDomain strips protocol schemes, port numbers, and path suffixes from domain strings.
func cleanDomain(domain string) string {
	d := strings.TrimSpace(domain)
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	if idx := strings.Index(d, "/"); idx != -1 {
		d = d[:idx]
	}
	if idx := strings.Index(d, ":"); idx != -1 {
		d = d[:idx]
	}
	return strings.ToLower(strings.TrimSpace(d))
}

// isValidDomain validates whether a domain string conforms to RFC hostname standards or wildcard syntax.
func isValidDomain(domain string) bool {
	if domain == "localhost" {
		return true
	}
	check := domain
	if strings.HasPrefix(check, "*.") {
		check = check[2:]
	}
	if len(check) > 253 || len(check) < 3 {
		return false
	}
	// Support sslip.io, nip.io, or standard domains
	return domainRegex.MatchString(check)
}

// UpdateSettingRequest holds the JSON payload for updating a global cluster setting key.
type UpdateSettingRequest struct {
	Value any `json:"value"`
}

// VerifyDomainRequest specifies parameters for testing DNS A-record propagation and SSL status.
type VerifyDomainRequest struct {
	Domain     string `json:"domain"`
	ExpectedIP string `json:"expectedIp,omitempty"`
}

// VerifyDomainResponse describes DNS resolution, A-record matches, and TLS certificate expiration.
type VerifyDomainResponse struct {
	Domain        string   `json:"domain"`
	OK            bool     `json:"ok"`    // the domain points to this cluster
	Valid         bool     `json:"valid"` // the domain is well formed
	DnsVerified   bool     `json:"dnsVerified"`
	ResolvedIPs   []string `json:"resolvedIps"`
	ExpectedIP    string   `json:"expectedIp"`
	SSLActive     bool     `json:"sslActive"`
	SSLStatus     string   `json:"sslStatus"` // "active", "pending_dns", "pending_acme", "error"
	SSLIssuer     string   `json:"sslIssuer,omitempty"`
	SSLExpiresAt  string   `json:"sslExpiresAt,omitempty"`
	SSLProblem    string   `json:"sslProblem,omitempty"` // why browsers reject the certificate
	Message       string   `json:"message"`
	LastCheckedAt string   `json:"lastCheckedAt"`
}

func registerSettingsRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/settings", func(r chi.Router) {
		// Domain verification & SSL check
		r.With(RequireAdmin).Post("/domain/verify", handleVerifyDomain(orch))

		// S3 Bucket Connectivity Test
		r.With(RequireAdmin).Post("/s3/test", handleTestS3(orch))

		// Notification Webhook / Alert Test
		r.With(RequireAdmin).Post("/notifications/test", handleTestNotifications(orch))

		r.With(RequireAdmin).Get("/mail-server", handleGetMailServer(orch))
		r.With(RequireAdmin).Put("/mail-server", handleSaveMailServer(orch))

		// GET /api/v1/settings
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			list, err := orch.Queries().ListSettings(r.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}

			admin := isAdmin(r)
			result := make(map[string]any)
			for _, item := range list {
				if !admin && !memberSettingKeys[item.Key] {
					continue
				}
				var parsed any
				if err := json.Unmarshal([]byte(item.Value), &parsed); err == nil {
					decrypted := decryptSettingValue(item.Key, parsed)
					result[item.Key] = sanitizeSettingValue(item.Key, decrypted)
				} else {
					decrypted := decryptSettingValue(item.Key, item.Value)
					result[item.Key] = sanitizeSettingValue(item.Key, decrypted)
				}
			}

			if !admin {
				result = maskCredentials(result).(map[string]any)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
		})

		// GET /api/v1/settings/{key}
		r.Get("/{key}", func(w http.ResponseWriter, r *http.Request) {
			key := chi.URLParam(r, "key")
			admin := isAdmin(r)
			if !admin && !memberSettingKeys[key] {
				RespondError(w, http.StatusForbidden, "administrator privileges required")
				return
			}
			setting, err := orch.Queries().GetSetting(r.Context(), key)
			if err != nil {
				http.Error(w, "setting not found", http.StatusNotFound)
				return
			}

			var parsed any
			if err := json.Unmarshal([]byte(setting.Value), &parsed); err == nil {
				decrypted := decryptSettingValue(key, parsed)
				sanitized := sanitizeSettingValue(key, decrypted)
				if !admin {
					sanitized = maskCredentials(sanitized)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(sanitized)
				return
			}

			decrypted := decryptSettingValue(key, setting.Value)
			sanitized := sanitizeSettingValue(key, decrypted)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"value": sanitized})
		})

		// PUT /api/v1/settings/{key}
		r.With(RequireAdmin).Put("/{key}", func(w http.ResponseWriter, r *http.Request) {
			key := chi.URLParam(r, "key")
			if !allowedSettingKeys[key] {
				RespondError(w, http.StatusBadRequest, "unknown setting key")
				return
			}
			var req UpdateSettingRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}

			if key == "domain_settings" {
				var ds struct {
					Domain string `json:"domain"`
				}
				if dsBytes, err := json.Marshal(req.Value); err == nil {
					if err := json.Unmarshal(dsBytes, &ds); err == nil && ds.Domain != "" {
						clean := cleanDomain(ds.Domain)
						if !isValidDomain(clean) {
							RespondError(w, http.StatusBadRequest, "Invalid domain format. Please provide a valid FQDN (e.g. console.example.com).")
							return
						}
					}
				}
			}

			if key == "backup_schedule" {
				backupScheduleMu.Lock()
				defer backupScheduleMu.Unlock()
			}
			var setting db.ClusterSetting
			if err := inTx(r.Context(), orch, func(q *db.Queries) (err error) {
				setting, err = storeSetting(r.Context(), q, key, req.Value)
				return err
			}); err != nil {
				RespondError(w, http.StatusInternalServerError, "could not save the settings: "+err.Error())
				return
			}

			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "update_setting",
				TargetType: "settings",
				TargetID:   key,
				TargetName: key,
			})
			if err := applySettings(r.Context(), orch, key); err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(setting)
		})

		// POST /api/v1/settings (batch save)
		r.With(RequireAdmin).Post("/", func(w http.ResponseWriter, r *http.Request) {
			var batch map[string]any
			if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}

			for k := range batch {
				if !allowedSettingKeys[k] {
					RespondError(w, http.StatusBadRequest, "unknown setting key")
					return
				}
			}

			if _, ok := batch["backup_schedule"]; ok {
				backupScheduleMu.Lock()
				defer backupScheduleMu.Unlock()
			}
			if err := inTx(r.Context(), orch, func(q *db.Queries) error {
				for k, v := range batch {
					if _, err := storeSetting(r.Context(), q, k, v); err != nil {
						return fmt.Errorf("%s: %w", k, err)
					}
				}
				return nil
			}); err != nil {
				RespondError(w, http.StatusInternalServerError, "nothing was saved: "+err.Error())
				return
			}
			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "batch_update_settings",
				TargetType: "settings",
				TargetID:   "cluster",
				TargetName: "Cluster Settings",
			})
			if err := applySettings(r.Context(), orch, slices.Collect(maps.Keys(batch))...); err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
		})
	})
}

// dropVerifiedState removes what verification found out about the domain in settings.
func dropVerifiedState(settings map[string]any) {
	for _, key := range []string{"dnsVerified", "sslActive", "sslStatus", "sslIssuer", "sslExpiresAt", "sslProblem", "lastCheckedAt"} {
		delete(settings, key)
	}
}

// mergeDomainSettings lays the saved fields over the stored ones, so a form that sends only its own
// fields keeps the rest. What was verified holds only for the domain it was verified for.
func mergeDomainSettings(saved, stored any) any {
	in, ok := saved.(map[string]any)
	if !ok {
		return saved
	}
	old, _ := stored.(map[string]any)
	merged := map[string]any{}
	maps.Copy(merged, old)
	maps.Copy(merged, in)
	before, _ := old["domain"].(string)
	after, _ := merged["domain"].(string)
	if cleanDomain(before) != cleanDomain(after) {
		dropVerifiedState(merged)
	}
	return merged
}

func handleVerifyDomain(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req VerifyDomainRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		domain := cleanDomain(req.Domain)
		if domain == "" {
			RespondError(w, http.StatusBadRequest, "domain is required")
			return
		}

		if !isValidDomain(domain) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":  "Invalid domain format. Please provide a valid FQDN (e.g. console.example.com).",
				"domain": domain,
				"valid":  false,
			})
			return
		}

		resp := checkDomain(r.Context(), orch, domain, req.ExpectedIP)
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "verify_cluster_domain",
			TargetType: "settings",
			TargetID:   "domain_settings",
			TargetName: domain,
			Metadata: map[string]interface{}{
				"dns_verified": resp.DnsVerified,
				"ssl_active":   resp.SSLActive,
				"ssl_status":   resp.SSLStatus,
				"expected_ip":  resp.ExpectedIP,
			},
		})

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
}

// checkDomain looks up where the domain points and which certificate it serves. It changes nothing.
func checkDomain(ctx context.Context, orch *orchestrator.Orchestrator, domain, wantIP string) VerifyDomainResponse {
	nodes, _ := orch.Queries().ListNodes(ctx)
	clusterHasPublicIP := clusterNodesHavePublicIP(nodes)

	// Resolve ExpectedIP if empty: prefer online leader's PublicIp, then online node PublicIp,
	// falling back to non-loopback private IP before 127.0.0.1.
	expectedIP := strings.TrimSpace(wantIP)
	if expectedIP == "" {
		expectedIP = resolveExpectedNodeIP(nodes)
	}
	if expectedIP == "" {
		expectedIP = "127.0.0.1"
	}

	lookupDomain := domain
	if strings.HasPrefix(lookupDomain, "*.") {
		lookupDomain = lookupDomain[2:]
	}

	// DNS resolution check
	var resolvedIPs []string
	dnsVerified := false
	isLocalDomain := lookupDomain == "localhost" || lookupDomain == "127.0.0.1" || strings.HasSuffix(lookupDomain, ".local")
	disallowPrivateMatch := !isLocalDomain && (clusterHasPublicIP || isPublicIP(expectedIP))

	if isLocalDomain {
		resolvedIPs = []string{"127.0.0.1"}
		dnsVerified = (expectedIP == "127.0.0.1" || expectedIP == "")
	} else if embeddedIP := extractWildcardDNSIP(lookupDomain); embeddedIP != "" {
		resolvedIPs = []string{embeddedIP}
		if embeddedIP == expectedIP && !(disallowPrivateMatch && isPrivateOrLoopbackIP(embeddedIP)) {
			dnsVerified = true
		}
	} else {
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		ips, err := lookupDomainIPs(lookupCtx, lookupDomain)
		if err == nil {
			for _, ip := range ips {
				ipStr := ip.String()
				resolvedIPs = append(resolvedIPs, ipStr)
				if ipStr == expectedIP && !(disallowPrivateMatch && isPrivateOrLoopbackIP(ipStr)) {
					dnsVerified = true
				}
			}
		}
	}

	// TLS/SSL reachability check
	sslActive := false
	sslStatus := "pending_dns"
	sslIssuer := ""
	sslExpiresAt := ""
	sslProblem := ""

	if dnsVerified {
		sslStatus = "pending_acme"
		if chain := servedCertificate(lookupDomain); len(chain) > 0 && !isTraefikDefault(chain[0]) {
			sslIssuer, sslExpiresAt = certificateIssuer(chain[0]), chain[0].NotAfter.UTC().Format(time.RFC3339)
			if sslProblem = certificateProblem(chain, lookupDomain, time.Now()); sslProblem == "" {
				sslActive, sslStatus = true, "active"
			} else {
				sslStatus = "error"
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	var message string
	if sslActive {
		message = fmt.Sprintf("Domain %s is properly pointed to %s with an active TLS certificate, issued by %s, valid until %s.", domain, expectedIP, sslIssuer, sslExpiresAt[:len(time.DateOnly)])
	} else if sslProblem != "" {
		message = fmt.Sprintf("DNS points to %s, but browsers reject the certificate: %s.", expectedIP, sslProblem)
	} else if dnsVerified {
		message = fmt.Sprintf("DNS points to %s. Let's Encrypt TLS certificate issue/challenge is being negotiated via Traefik.", expectedIP)
	} else {
		if len(resolvedIPs) == 0 {
			message = fmt.Sprintf("No DNS A record found for %s. Point an A record to cluster leader IP %s.", domain, expectedIP)
		} else {
			message = fmt.Sprintf("DNS for %s resolves to [%s], but cluster leader expects %s.", domain, strings.Join(resolvedIPs, ", "), expectedIP)
		}
	}

	return VerifyDomainResponse{
		Domain:        domain,
		OK:            dnsVerified,
		Valid:         true,
		DnsVerified:   dnsVerified,
		ResolvedIPs:   resolvedIPs,
		ExpectedIP:    expectedIP,
		SSLActive:     sslActive,
		SSLStatus:     sslStatus,
		SSLIssuer:     sslIssuer,
		SSLExpiresAt:  sslExpiresAt,
		SSLProblem:    sslProblem,
		Message:       message,
		LastCheckedAt: nowStr,
	}
}

// How long the recorded state of the console's domain holds. A certificate comes minutes after the save.
const consoleDomainCheckEvery = 5 * time.Minute

// StartConsoleDomainWatcher records the state of the saved console domain, soon after each save and
// then regularly. A save does not wait for it, DNS can be slow.
func StartConsoleDomainWatcher(ctx context.Context, orch *orchestrator.Orchestrator, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := recordConsoleDomain(ctx, orch, now); err != nil {
					log.Printf("[tako-server] check the console domain: %v", err)
				}
			}
		}
	}()
}

func recordConsoleDomain(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) error {
	row, err := orch.Queries().GetSetting(ctx, "domain_settings")
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.Value == "") {
		return nil
	}
	if err != nil {
		return err
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(row.Value), &settings); err != nil {
		return err
	}
	stored, _ := settings["domain"].(string)
	domain := cleanDomain(stored)
	lastCheck, _ := settings["lastCheckedAt"].(string)
	checkedAt, _ := time.Parse(time.RFC3339, lastCheck)
	if domain == "" || now.Sub(checkedAt) < consoleDomainCheckEvery {
		return nil
	}

	wantIP, _ := settings["customDnsIp"].(string)
	res := checkDomain(ctx, orch, domain, wantIP)
	dropVerifiedState(settings)
	settings["dnsVerified"], settings["sslActive"], settings["sslStatus"] = res.DnsVerified, res.SSLActive, res.SSLStatus
	settings["lastCheckedAt"] = res.LastCheckedAt
	if res.SSLExpiresAt != "" {
		settings["sslIssuer"], settings["sslExpiresAt"] = res.SSLIssuer, res.SSLExpiresAt
	}
	if res.SSLProblem != "" {
		settings["sslProblem"] = res.SSLProblem
	}
	value, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	// Settings saved during the check win; the next round checks those.
	_, err = orch.DB().ExecContext(ctx, "UPDATE cluster_settings SET value = ? WHERE key = 'domain_settings' AND value = ?", string(value), row.Value)
	return err
}

// storeSetting saves a setting. Credentials sent back masked keep their stored value.
func storeSetting(ctx context.Context, q *db.Queries, key string, value any) (db.ClusterSetting, error) {
	existing, err := q.GetSetting(ctx, key)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return db.ClusterSetting{}, err
	}
	var stored any
	if existing.Value != "" && json.Unmarshal([]byte(existing.Value), &stored) == nil {
		stored = decryptSettingValue(key, stored)
		value = restoreRedactedValues(value, stored)
		switch key {
		case "domain_settings":
			value = mergeDomainSettings(value, stored)
		case "backup_schedule":
			keepLastBackup(stored, value)
		}
	}
	if settings, ok := value.(map[string]any); ok && key == "domain_settings" {
		delete(settings, "lastCheckedAt") // due for StartConsoleDomainWatcher
	}
	// The switch is off on a new installation, and whoever fills in a channel wants its messages (#689).
	if settings, ok := value.(map[string]any); ok && key == "platform_settings" && hasChannel(settings) && !hasChannel(stored) {
		settings["notificationsEnabled"] = true
	}
	raw, err := json.Marshal(encryptSettingValue(key, value))
	if err != nil {
		return db.ClusterSetting{}, err
	}
	return q.SetSetting(ctx, db.SetSettingParams{Key: key, Value: string(raw)})
}

func hasChannel(platformSettings any) bool {
	var cfg orchestrator.NotificationSettings
	raw, err := json.Marshal(platformSettings)
	return err == nil && json.Unmarshal(raw, &cfg) == nil && cfg.HasChannel()
}

// applySettings brings the ingress in line with settings that were just saved.
func applySettings(ctx context.Context, orch *orchestrator.Orchestrator, keys ...string) error {
	domain := slices.Contains(keys, "domain_settings")
	if domain || slices.Contains(keys, "platform_settings") {
		orch.RequestPlaceholderSyncAll(ctx)
		if err := orch.SyncAllFugu(ctx); err != nil {
			return err
		}
	}
	if domain {
		if err := SyncConsoleTraefikConfig(ctx, orch); err != nil {
			return fmt.Errorf("the settings are saved, but the console's route could not be written: %w", err)
		}
	}
	return nil
}

var sensitiveSettingKeys = map[string]bool{
	"privatekey":            true,
	"private_key":           true,
	"clientsecret":          true,
	"client_secret":         true,
	"webhooksecret":         true,
	"webhook_secret":        true,
	"secretaccesskey":       true,
	"secret_access_key":     true,
	"secretkey":             true,
	"secret_key":            true,
	"cloudflareapitoken":    true,
	"cloudflare_api_token":  true,
	"apitoken":              true,
	"api_token":             true,
	"apikey":                true,
	"api_key":               true,
	"bottoken":              true,
	"bot_token":             true,
	"telegrambottoken":      true,
	"telegram_bot_token":    true,
	"alertwebhooksecret":    true,
	"recoverycodes":         true,
	"recovery_codes":        true,
	"secret":                true,
	"password":              true,
	"smtppassword":          true,
	"smtp_password":         true,
	"token":                 true,
	"github_token":          true,
	"github_webhook_secret": true,
}

// encryptedAtRestExtraKeys lists credential fields encrypted in SQLite at rest in addition to
// sensitiveSettingKeys (for example S3 access key IDs and outbound notification webhook URLs).
var encryptedAtRestExtraKeys = map[string]bool{
	"accesskeyid":       true,
	"access_key_id":     true,
	"accesskey":         true,
	"access_key":        true,
	"webhookurl":        true,
	"webhook_url":       true,
	"discordwebhook":    true,
	"discord_webhook":   true,
	"slackwebhook":      true,
	"slack_webhook":     true,
	"slackwebhookurl":   true,
	"slack_webhook_url": true,
	"alertwebhookurl":   true,
	"heartbeaturl":      true,
}

func isSensitiveKey(k string) bool {
	lk := strings.ToLower(strings.TrimSpace(k))
	if sensitiveSettingKeys[lk] {
		return true
	}
	if strings.HasSuffix(lk, "_secret") ||
		strings.HasSuffix(lk, "_token") ||
		strings.HasSuffix(lk, "_password") ||
		strings.HasSuffix(lk, "_private_key") ||
		strings.HasSuffix(lk, "_api_key") ||
		strings.HasSuffix(lk, "bottoken") ||
		strings.HasSuffix(lk, "apitoken") {
		return true
	}
	return false
}

func isEncryptedSettingField(k string) bool {
	if isSensitiveKey(k) {
		return true
	}
	lk := strings.ToLower(strings.TrimSpace(k))
	if encryptedAtRestExtraKeys[lk] {
		return true
	}
	return strings.HasSuffix(lk, "_access_key") || strings.HasSuffix(lk, "_access_key_id")
}

func encryptSettingValue(settingKey string, val any) any {
	if settingKey == "user_invites" {
		return val
	}
	if isEncryptedSettingField(settingKey) {
		if s, ok := val.(string); ok && s != "" && !strings.HasPrefix(s, "enc:v1:") {
			if enc, err := security.Encrypt(s); err == nil {
				return enc
			}
		}
	}
	switch v := val.(type) {
	case map[string]any:
		res := make(map[string]any, len(v))
		for k, item := range v {
			if isEncryptedSettingField(k) {
				if s, isStr := item.(string); isStr && s != "" {
					if !strings.HasPrefix(s, "enc:v1:") {
						if enc, err := security.Encrypt(s); err == nil {
							res[k] = enc
							continue
						}
					}
					res[k] = s
					continue
				} else if sl, isSlice := item.([]any); isSlice && len(sl) > 0 {
					encSlice := make([]any, len(sl))
					for i, elem := range sl {
						if es, ok := elem.(string); ok && es != "" && !strings.HasPrefix(es, "enc:v1:") {
							if enc, err := security.Encrypt(es); err == nil {
								encSlice[i] = enc
								continue
							}
						}
						encSlice[i] = elem
					}
					res[k] = encSlice
					continue
				}
			}
			res[k] = encryptSettingValue(k, item)
		}
		return res
	case []any:
		res := make([]any, len(v))
		for i, item := range v {
			res[i] = encryptSettingValue(settingKey, item)
		}
		return res
	default:
		return val
	}
}

func decryptSettingValue(settingKey string, val any) any {
	if settingKey == "user_invites" {
		return val
	}
	switch v := val.(type) {
	case string:
		if strings.HasPrefix(v, "enc:v1:") {
			if dec, err := security.Decrypt(v); err == nil {
				return dec
			}
		}
		return v
	case map[string]any:
		res := make(map[string]any, len(v))
		for k, item := range v {
			res[k] = decryptSettingValue(k, item)
		}
		return res
	case []any:
		res := make([]any, len(v))
		for i, item := range v {
			res[i] = decryptSettingValue(settingKey, item)
		}
		return res
	default:
		return val
	}
}

func scrubSettingSecrets(settingKey string, val any) (any, bool) {
	switch v := val.(type) {
	case map[string]any:
		changed := false
		res := make(map[string]any, len(v))
		for k, item := range v {
			if isEncryptedSettingField(k) {
				changed = true
				continue
			}
			cleaned, childChanged := scrubSettingSecrets(k, item)
			if childChanged {
				changed = true
			}
			res[k] = cleaned
		}
		return res, changed
	case []any:
		changed := false
		res := make([]any, len(v))
		for i, item := range v {
			cleaned, childChanged := scrubSettingSecrets(settingKey, item)
			if childChanged {
				changed = true
			}
			res[i] = cleaned
		}
		return res, changed
	default:
		return val, false
	}
}

// memberSettingKeys are the settings the console needs for every user. All others, such as pending
// invitations, are for admins.
var memberSettingKeys = map[string]bool{
	"platform_settings": true,
	"domain_settings":   true,
	"backup_schedule":   true,
	"s3_buckets":        true,
	"git_providers":     true,
	"synced_repos":      true,
}

func isAdmin(r *http.Request) bool {
	user, ok := GetUserFromContext(r.Context())
	return ok && user.Role == "admin"
}

// maskCredentials also hides what admins may read back, such as webhook URLs and access key IDs.
func maskCredentials(val any) any {
	switch v := val.(type) {
	case map[string]any:
		for k, item := range v {
			if s, ok := item.(string); ok && s != "" && isEncryptedSettingField(k) {
				v[k] = secretMask
				continue
			}
			v[k] = maskCredentials(item)
		}
	case []any:
		for i := range v {
			v[i] = maskCredentials(v[i])
		}
	}
	return val
}

// keepLastBackup carries the result of the last snapshot over to an edited schedule. Only a snapshot
// may change it: without it the next one is due at once.
func keepLastBackup(stored, value any) {
	next, ok := value.(map[string]any)
	if !ok {
		return
	}
	last, _ := stored.(map[string]any)
	for _, field := range []string{"lastBackupAt", "lastBackupStatus"} {
		if v, ok := last[field]; ok {
			next[field] = v
		}
	}
}

func sanitizeSettingValue(settingKey string, val any) any {
	if settingKey == "user_invites" {
		return val
	}
	if isSensitiveKey(settingKey) {
		if s, ok := val.(string); ok && s != "" {
			return "••••••••"
		}
	}
	switch v := val.(type) {
	case map[string]any:
		res := make(map[string]any, len(v))
		for k, item := range v {
			if isSensitiveKey(k) {
				if _, isStr := item.(string); isStr && item != "" {
					res[k] = "••••••••"
					continue
				} else if sl, isSlice := item.([]any); isSlice && len(sl) > 0 {
					masked := make([]any, len(sl))
					for i := range sl {
						masked[i] = "••••••••"
					}
					res[k] = masked
					continue
				}
			}
			res[k] = sanitizeSettingValue(k, item)
		}
		return res
	case []any:
		res := make([]any, len(v))
		for i, item := range v {
			res[i] = sanitizeSettingValue(settingKey, item)
		}
		return res
	default:
		return val
	}
}

func restoreRedactedValues(incoming, existing any) any {
	switch in := incoming.(type) {
	case string:
		if in == "••••••••" {
			if exStr, ok := existing.(string); ok {
				return exStr
			}
		}
		return in
	case map[string]any:
		exMap, _ := existing.(map[string]any)
		res := make(map[string]any, len(in))
		for k, v := range in {
			if exMap != nil {
				res[k] = restoreRedactedValues(v, exMap[k])
			} else {
				res[k] = v
			}
		}
		return res
	case []any:
		exSlice, _ := existing.([]any)
		res := make([]any, len(in))
		for i, v := range in {
			if exSlice != nil && i < len(exSlice) {
				res[i] = restoreRedactedValues(v, exSlice[i])
			} else {
				res[i] = v
			}
		}
		return res
	default:
		return incoming
	}
}

type TestS3Request struct {
	Endpoint       string `json:"endpoint"`
	Bucket         string `json:"bucket"`
	Region         string `json:"region"`
	AccessKey      string `json:"accessKey"`
	SecretKey      string `json:"secretKey"`
	ForcePathStyle *bool  `json:"forcePathStyle"`
}

type TestS3Response struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Error   string `json:"error,omitempty"`
}

func handleTestS3(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req TestS3Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		if req.Endpoint == "" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(TestS3Response{
				OK:    false,
				Error: "S3 Endpoint URL is required.",
			})
			return
		}

		if req.Bucket == "" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(TestS3Response{
				OK:    false,
				Error: "Bucket name is required.",
			})
			return
		}

		bucket := S3BucketConfig{
			Endpoint: req.Endpoint, Region: req.Region, Bucket: req.Bucket,
			AccessKeyID: req.AccessKey, SecretAccessKey: req.SecretKey, ForcePathStyle: req.ForcePathStyle,
		}
		testReq, err := http.NewRequestWithContext(r.Context(), http.MethodHead, bucket.objectURL(""), nil)
		if err != nil || testReq.URL.Host == "" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(TestS3Response{
				OK:    false,
				Error: fmt.Sprintf("Invalid S3 endpoint URL: %s", req.Endpoint),
			})
			return
		}
		client := &http.Client{Timeout: 6 * time.Second}

		unset := func(v string) bool { return v == "" || v == secretMask }
		if unset(bucket.SecretAccessKey) || unset(bucket.AccessKeyID) {
			storedBuckets, _ := loadS3Buckets(r.Context(), orch)
			for _, sb := range storedBuckets {
				if sb.Bucket == req.Bucket && (sb.Endpoint == req.Endpoint || sb.AccessKeyID == req.AccessKey) {
					if unset(bucket.SecretAccessKey) {
						bucket.SecretAccessKey = sb.SecretAccessKey
					}
					if unset(bucket.AccessKeyID) {
						bucket.AccessKeyID = sb.AccessKeyID
					}
					break
				}
			}
		}
		if !unset(bucket.AccessKeyID) && !unset(bucket.SecretAccessKey) {
			signS3Request(testReq, &bucket, sha256Hex(nil), "")
		}

		resp, err := client.Do(testReq)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(TestS3Response{
				OK:    false,
				Error: fmt.Sprintf("Connection failed to %s: %v", testReq.URL.Host, err),
			})
			return
		}
		defer resp.Body.Close()

		w.Header().Set("Content-Type", "application/json")
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			_ = json.NewEncoder(w).Encode(TestS3Response{
				OK:      true,
				Message: fmt.Sprintf("Bucket '%s' on %s reached and credentials verified (HTTP %d).", req.Bucket, testReq.URL.Host, resp.StatusCode),
			})
			return
		}

		errMsg := fmt.Sprintf("S3 endpoint returned error HTTP %d for bucket '%s'.", resp.StatusCode, req.Bucket)
		switch resp.StatusCode {
		case http.StatusForbidden:
			errMsg = fmt.Sprintf("Access denied (HTTP 403): Invalid credentials or insufficient permissions for bucket '%s'.", req.Bucket)
		case http.StatusUnauthorized:
			errMsg = fmt.Sprintf("Unauthorized (HTTP 401): Check Access Key ID and Secret Access Key.")
		case http.StatusNotFound:
			errMsg = fmt.Sprintf("Bucket '%s' not found on %s (HTTP 404).", req.Bucket, testReq.URL.Host)
		}

		_ = json.NewEncoder(w).Encode(TestS3Response{
			OK:    false,
			Error: errMsg,
		})
	}
}

type TestNotificationRequest struct {
	WebhookURL       string `json:"webhookUrl,omitempty"`
	SlackWebhookURL  string `json:"slackWebhookUrl,omitempty"`
	TelegramBotToken string `json:"telegramBotToken,omitempty"`
	TelegramChatID   string `json:"telegramChatId,omitempty"`

	AlertWebhookURL    string `json:"alertWebhookUrl,omitempty"`
	AlertWebhookSecret string `json:"alertWebhookSecret,omitempty"`

	EmailRecipients string `json:"emailRecipients,omitempty"`
}

type NotificationChannelResult struct {
	Channel    string `json:"channel"`
	OK         bool   `json:"ok"`
	StatusCode int    `json:"statusCode,omitempty"`
	Error      string `json:"error,omitempty"`
}

// telegramAPIBase is a variable so tests can point the Telegram test at a local server.
var telegramAPIBase = "https://api.telegram.org"

const redactedSettingValue = "••••••••"

// storedSecret returns the saved platform setting when the console sends back the masked
// placeholder it received from the settings API.
func storedSecret(ctx context.Context, orch *orchestrator.Orchestrator, field, sent string) string {
	if sent != redactedSettingValue {
		return sent
	}
	row, err := orch.Queries().GetSetting(ctx, "platform_settings")
	if err != nil {
		return ""
	}
	var cfg map[string]any
	if json.Unmarshal([]byte(row.Value), &cfg) != nil {
		return ""
	}
	stored, _ := cfg[field].(string)
	secret, err := security.Decrypt(stored)
	if err != nil {
		return stored
	}
	return secret
}

func dispatchTestWebhook(ctx context.Context, client *http.Client, channel, targetURL string, payload any) NotificationChannelResult {
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		return NotificationChannelResult{
			Channel: channel,
			OK:      false,
			Error:   "invalid webhook URL scheme",
		}
	}
	body, _ := json.Marshal(payload)
	postReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return NotificationChannelResult{
			Channel: channel,
			OK:      false,
			Error:   err.Error(),
		}
	}
	postReq.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(postReq)
	if err != nil {
		// The error repeats the URL, which holds the channel's secret.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return NotificationChannelResult{
			Channel: channel,
			OK:      false,
			Error:   err.Error(),
		}
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return NotificationChannelResult{
			Channel:    channel,
			OK:         true,
			StatusCode: resp.StatusCode,
		}
	}
	return NotificationChannelResult{
		Channel:    channel,
		OK:         false,
		StatusCode: resp.StatusCode,
		Error:      fmt.Sprintf("HTTP %d", resp.StatusCode),
	}
}

func handleTestNotifications(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req TestNotificationRequest
		_ = json.NewDecoder(r.Body).Decode(&req)

		client := &http.Client{Timeout: 4 * time.Second}
		results := make([]NotificationChannelResult, 0, 3)

		if strings.TrimSpace(req.WebhookURL) != "" {
			res := dispatchTestWebhook(r.Context(), client, "Discord Webhook", strings.TrimSpace(req.WebhookURL), map[string]any{
				"content": "🐙 **Takō Platform Alert Test**: Outbound webhook telemetry integration verified successfully.",
				"embeds": []map[string]any{
					{
						"title":       "Cluster Monitoring Notification Test",
						"description": "Synthetic alert triggered from Tako Platform Settings.",
						"color":       3066993,
						"timestamp":   time.Now().UTC().Format(time.RFC3339),
					},
				},
			})
			results = append(results, res)
		}

		if strings.TrimSpace(req.SlackWebhookURL) != "" && !strings.Contains(req.SlackWebhookURL, "XXXXX") {
			res := dispatchTestWebhook(r.Context(), client, "Slack Webhook", strings.TrimSpace(req.SlackWebhookURL), map[string]any{
				"text": "🐙 *Takō Platform Alert Test*: Outbound Slack integration verified successfully.",
			})
			results = append(results, res)
		}

		telegramToken := storedSecret(r.Context(), orch, "telegramBotToken", strings.TrimSpace(req.TelegramBotToken))
		if telegramToken != "" && strings.TrimSpace(req.TelegramChatID) != "" {
			res := dispatchTestWebhook(r.Context(), client, "Telegram Bot", telegramAPIBase+"/bot"+telegramToken+"/sendMessage", map[string]any{
				"chat_id": strings.TrimSpace(req.TelegramChatID),
				"text":    "Tako test alert: this chat will receive deployment results.",
			})
			res.Error = strings.ReplaceAll(res.Error, telegramToken, "[token]")
			results = append(results, res)
		}

		if target := strings.TrimSpace(req.AlertWebhookURL); target != "" {
			secret := storedSecret(r.Context(), orch, "alertWebhookSecret", strings.TrimSpace(req.AlertWebhookSecret))
			res := NotificationChannelResult{Channel: "Webhook", OK: true}
			if err := orchestrator.PostWebhook(r.Context(), client, target, secret, map[string]any{
				"event": "test", "title": "Tako test alert", "body": "This URL will receive deployment results and alerts.",
				"sentAt": time.Now().UTC().Format(time.RFC3339),
			}); err != nil {
				res.OK, res.Error = false, err.Error()
			}
			results = append(results, res)
		}

		if strings.TrimSpace(req.EmailRecipients) != "" {
			res := NotificationChannelResult{Channel: "Email", OK: true}
			if err := orch.SendEmail(r.Context(), req.EmailRecipients, "Tako test alert", "This address will receive deployment results and alerts."); err != nil {
				res.OK, res.Error = false, err.Error()
			}
			results = append(results, res)
		}

		if len(results) == 0 {
			RespondJSON(w, http.StatusBadRequest, map[string]any{
				"ok":    false,
				"error": "No notification channel is configured. Add a Discord webhook, a Slack webhook, a Telegram bot, a webhook or an email address, then test again.",
			})
			return
		}

		var succeeded, failed []string
		for _, res := range results {
			if res.OK {
				succeeded = append(succeeded, res.Channel)
			} else {
				failed = append(failed, fmt.Sprintf("%s (%s)", res.Channel, res.Error))
			}
		}

		targetName := strings.Join(succeeded, ", ")
		if targetName == "" {
			targetName = "failed"
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "test_notifications",
			TargetType: "notifications",
			TargetID:   "outbound_webhooks",
			TargetName: targetName,
		})

		if len(succeeded) == 0 {
			RespondJSON(w, http.StatusBadGateway, map[string]any{
				"ok":      false,
				"error":   "All configured notification channels failed: " + strings.Join(failed, ", ") + ".",
				"results": results,
			})
			return
		}

		message := fmt.Sprintf("Test alert dispatched via %s.", strings.Join(succeeded, ", "))
		if len(failed) > 0 {
			message += fmt.Sprintf(" Failed: %s.", strings.Join(failed, ", "))
		}
		RespondJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": message,
			"results": results,
		})
	}
}
