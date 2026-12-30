package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

var traefikNameSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_\-]`)

// TraefikAccessLogEntry parses and represents a parsed Traefik HTTP edge access log record.
type TraefikAccessLogEntry struct {
	Timestamp   string  `json:"timestamp"`
	ClientIP    string  `json:"clientIp"`
	PeerIP      string  `json:"peerIp,omitempty"`
	Method      string  `json:"method"`
	Path        string  `json:"path"`
	Protocol    string  `json:"protocol"`
	StatusCode  int     `json:"statusCode"`
	DurationMs  float64 `json:"durationMs"`
	RouterName  string  `json:"routerName"`
	ServiceName string  `json:"serviceName"`
	UserAgent   string  `json:"userAgent"`
	NodeID      string  `json:"nodeId,omitempty"`
	NodeName    string  `json:"nodeName,omitempty"`
	Host        string  `json:"host,omitempty"`
	// Country is the visitor country code, set only when the admin turned on
	// visitor countries and a country database is installed.
	Country string `json:"country,omitempty"`
	// Fugu is there in the live stream when Fugu took the request for an attack.
	Fugu *AccessLogAttack `json:"fugu,omitempty"`
	// RawJSON is the whole Traefik line. It holds headers and backend addresses, so it stays here.
	RawJSON string `json:"-"`
	// LoggedAt is when the line was written, which is when the request ended. Timestamp is when it
	// began, so a slow request is written after later ones.
	LoggedAt time.Time `json:"-"`
}

func registerIngressRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/ingress", func(r chi.Router) {
		r.Get("/access-logs", handleGetGlobalTraefikAccessLogs(orch))
		r.Get("/visitor-country", handleVisitorCountryStatus(orch))
	})
	r.Route("/traefik", func(r chi.Router) {
		r.Get("/access-logs", handleGetGlobalTraefikAccessLogs(orch))
	})
}

// handleGetGlobalTraefikAccessLogs filters and aggregates access logs from edge proxy containers.
func handleGetGlobalTraefikAccessLogs(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeID := r.URL.Query().Get("nodeId")
		if nodeID == "" {
			nodeID = r.URL.Query().Get("node_id")
		}

		serviceID := r.URL.Query().Get("serviceId")
		if serviceID == "" {
			serviceID = r.URL.Query().Get("service_id")
		}

		statusFilter := r.URL.Query().Get("status")
		methodFilter := strings.ToUpper(r.URL.Query().Get("method"))
		searchFilter := strings.ToLower(r.URL.Query().Get("search"))

		limit := 100
		if lStr := r.URL.Query().Get("limit"); lStr != "" {
			if lVal, err := strconv.Atoi(lStr); err == nil && lVal > 0 {
				limit = lVal
				if limit > 500 {
					limit = 500
				}
			}
		}

		allNodes, _ := orch.Queries().ListNodes(r.Context())
		allServices, _ := orch.Queries().ListAllServices(r.Context())

		var targetNodes []db.Node
		if nodeID != "" {
			for _, n := range allNodes {
				if n.ID == nodeID {
					targetNodes = append(targetNodes, n)
					break
				}
			}
		} else {
			targetNodes = allNodes
		}

		var targetServices []db.Service
		var serviceFilterTokens []string
		var serviceDomains []string
		if serviceID != "" {
			for _, s := range allServices {
				if s.ID == serviceID || s.Slug == serviceID {
					targetServices = append(targetServices, s)
					serviceFilterTokens = serviceAccessLogTokens(s)
					if doms, err := orch.Queries().ListServiceDomains(r.Context(), s.ID); err == nil {
						for _, d := range doms {
							if dom := strings.ToLower(strings.TrimSpace(d.Domain)); dom != "" {
								serviceDomains = append(serviceDomains, dom)
							}
						}
					}
					break
				}
			}
			if len(targetServices) == 0 {
				RespondError(w, http.StatusNotFound, "service not found")
				return
			}
		} else {
			targetServices = allServices
		}

		perNode := make([][]TraefikAccessLogEntry, len(targetNodes))
		var wg sync.WaitGroup
		for i, n := range targetNodes {
			var nodeServices []db.Service
			for _, s := range targetServices {
				if s.NodeID == n.ID {
					nodeServices = append(nodeServices, s)
				}
			}
			wg.Go(func() {
				perNode[i] = fetchTraefikAccessLogs(r.Context(), orch, n, nodeServices, serviceFilterTokens, serviceDomains, statusFilter, methodFilter, searchFilter, limit)
			})
		}
		wg.Wait()

		aggregated := make([]TraefikAccessLogEntry, 0)
		for _, entries := range perNode {
			aggregated = append(aggregated, entries...)
		}
		sortNewestFirst(aggregated)
		if len(aggregated) > limit {
			aggregated = aggregated[:limit]
		}

		attachVisitorCountries(r.Context(), orch, aggregated)

		RespondJSON(w, http.StatusOK, aggregated)
	}
}

func handleGetNodeTraefikAccessLogs(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		node, err := orch.Queries().GetNodeByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "node not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		services, _ := orch.Queries().ListServicesByNode(r.Context(), id)
		statusFilter := r.URL.Query().Get("status")
		methodFilter := strings.ToUpper(r.URL.Query().Get("method"))
		searchFilter := strings.ToLower(r.URL.Query().Get("search"))
		limit := 50
		if lStr := r.URL.Query().Get("limit"); lStr != "" {
			if lVal, err := strconv.Atoi(lStr); err == nil && lVal > 0 {
				limit = lVal
				if limit > 500 {
					limit = 500
				}
			}
		}

		logs := fetchTraefikAccessLogs(r.Context(), orch, node, services, nil, nil, statusFilter, methodFilter, searchFilter, limit)
		attachVisitorCountries(r.Context(), orch, logs)
		RespondJSON(w, http.StatusOK, logs)
	}
}

func handleGetServiceTraefikAccessLogs(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		srv, err := orch.Queries().GetServiceByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "service not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		node, _ := orch.Queries().GetNodeByID(r.Context(), srv.NodeID)
		var serviceDomains []string
		if doms, err := orch.Queries().ListServiceDomains(r.Context(), srv.ID); err == nil {
			for _, d := range doms {
				if dom := strings.ToLower(strings.TrimSpace(d.Domain)); dom != "" {
					serviceDomains = append(serviceDomains, dom)
				}
			}
		}

		statusFilter := r.URL.Query().Get("status")
		methodFilter := strings.ToUpper(r.URL.Query().Get("method"))
		searchFilter := strings.ToLower(r.URL.Query().Get("search"))
		limit := 50
		if lStr := r.URL.Query().Get("limit"); lStr != "" {
			if lVal, err := strconv.Atoi(lStr); err == nil && lVal > 0 {
				limit = lVal
				if limit > 500 {
					limit = 500
				}
			}
		}

		serviceTokens := serviceAccessLogTokens(srv)
		logs := fetchTraefikAccessLogs(r.Context(), orch, node, []db.Service{srv}, serviceTokens, serviceDomains, statusFilter, methodFilter, searchFilter, limit)
		attachVisitorCountries(r.Context(), orch, logs)
		RespondJSON(w, http.StatusOK, logs)
	}
}

func sortNewestFirst(entries []TraefikAccessLogEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		ti, errI := time.Parse(time.RFC3339Nano, entries[i].Timestamp)
		tj, errJ := time.Parse(time.RFC3339Nano, entries[j].Timestamp)
		if errI == nil && errJ == nil {
			return ti.After(tj)
		}
		return entries[i].Timestamp > entries[j].Timestamp
	})
}

type rawTraefikLogJSON struct {
	StartUTC         string  `json:"StartUTC"`
	StartLocal       string  `json:"StartLocal"`
	Time             string  `json:"time"`
	ClientHost       string  `json:"ClientHost"`
	ClientAddr       string  `json:"ClientAddr"`
	DownstreamStatus int     `json:"DownstreamStatus"`
	OriginStatus     int     `json:"OriginStatus"`
	Duration         float64 `json:"Duration"`
	OriginDuration   float64 `json:"OriginDuration"`
	RequestHost      string  `json:"RequestHost"`
	RequestMethod    string  `json:"RequestMethod"`
	RequestPath      string  `json:"RequestPath"`
	RequestProtocol  string  `json:"RequestProtocol"`
	RouterName       string  `json:"RouterName"`
	ServiceName      string  `json:"ServiceName"`
	RequestUserAgent string  `json:"request_User-Agent"`

	Timestamp  string  `json:"timestamp"`
	ClientIP   string  `json:"clientIp"`
	Method     string  `json:"method"`
	Path       string  `json:"path"`
	Protocol   string  `json:"protocol"`
	StatusCode int     `json:"statusCode"`
	DurationMs float64 `json:"durationMs"`
	UserAgent  string  `json:"userAgent"`
	Host       string  `json:"host"`
	NodeID     string  `json:"nodeId"`
	NodeName   string  `json:"nodeName"`
}

func stripDockerLogTimestampPrefix(line string) string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "{") {
		return line
	}
	if idx := strings.IndexByte(line, ' '); idx > 0 {
		prefix := strings.TrimSpace(line[:idx])
		rest := strings.TrimSpace(line[idx+1:])
		if strings.HasPrefix(rest, "{") {
			if _, err := time.Parse(time.RFC3339Nano, prefix); err == nil {
				return rest
			}
		}
	}
	return line
}

func parseTraefikLogEntry(line string, node db.Node) (TraefikAccessLogEntry, bool) {
	jsonLine := stripDockerLogTimestampPrefix(line)
	if jsonLine == "" || !strings.HasPrefix(jsonLine, "{") {
		return TraefikAccessLogEntry{}, false
	}

	var raw rawTraefikLogJSON
	if err := json.Unmarshal([]byte(jsonLine), &raw); err != nil {
		return TraefikAccessLogEntry{}, false
	}

	// Reject non-access-log JSON lines (such as Traefik startup/info log lines).
	hasHTTPField := raw.RequestMethod != "" ||
		raw.Method != "" ||
		raw.RequestPath != "" ||
		raw.Path != "" ||
		raw.DownstreamStatus != 0 ||
		raw.OriginStatus != 0 ||
		raw.StatusCode != 0 ||
		raw.RouterName != ""
	if !hasHTTPField {
		return TraefikAccessLogEntry{}, false
	}

	// Do not misattribute local access logs to another worker node if raw entry specifies node ID
	if raw.NodeID != "" && node.ID != "" && raw.NodeID != node.ID {
		return TraefikAccessLogEntry{}, false
	}

	entry := TraefikAccessLogEntry{
		NodeID:   node.ID,
		NodeName: node.Name,
		RawJSON:  jsonLine,
	}

	if raw.Timestamp != "" {
		entry.Timestamp = raw.Timestamp
	} else if raw.StartUTC != "" {
		entry.Timestamp = raw.StartUTC
	} else if raw.Time != "" {
		entry.Timestamp = raw.Time
	} else if raw.StartLocal != "" {
		entry.Timestamp = raw.StartLocal
	} else {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}

	stamp, _, _ := strings.Cut(strings.TrimSpace(line), " ")
	loggedAt, err := time.Parse(time.RFC3339Nano, stamp) // from Docker
	if err != nil {
		loggedAt, _ = time.Parse(time.RFC3339Nano, entry.Timestamp)
	}
	entry.LoggedAt = loggedAt

	if raw.ClientIP != "" {
		entry.ClientIP = raw.ClientIP
	} else if raw.ClientHost != "" {
		entry.ClientIP = raw.ClientHost
	} else if raw.ClientAddr != "" {
		entry.ClientIP = raw.ClientAddr
	} else {
		entry.ClientIP = "127.0.0.1"
	}
	if peer, err := netip.ParseAddrPort(raw.ClientAddr); err == nil {
		entry.PeerIP = peer.Addr().Unmap().String()
	}

	if raw.Method != "" {
		entry.Method = strings.ToUpper(raw.Method)
	} else if raw.RequestMethod != "" {
		entry.Method = strings.ToUpper(raw.RequestMethod)
	} else {
		entry.Method = "GET"
	}

	if raw.Path != "" {
		entry.Path = raw.Path
	} else if raw.RequestPath != "" {
		entry.Path = raw.RequestPath
	} else {
		entry.Path = "/"
	}

	if raw.Protocol != "" {
		entry.Protocol = raw.Protocol
	} else if raw.RequestProtocol != "" {
		entry.Protocol = raw.RequestProtocol
	} else {
		entry.Protocol = "HTTP/1.1"
	}

	if raw.StatusCode != 0 {
		entry.StatusCode = raw.StatusCode
	} else if raw.DownstreamStatus != 0 {
		entry.StatusCode = raw.DownstreamStatus
	} else if raw.OriginStatus != 0 {
		entry.StatusCode = raw.OriginStatus
	} else {
		entry.StatusCode = 200
	}

	if raw.DurationMs != 0 {
		entry.DurationMs = raw.DurationMs
	} else if raw.Duration != 0 {
		// Traefik JSON access logs report Duration in nanoseconds.
		entry.DurationMs = raw.Duration / 1e6
	} else if raw.OriginDuration != 0 {
		entry.DurationMs = raw.OriginDuration / 1e6
	} else {
		entry.DurationMs = 0
	}

	if raw.RouterName != "" {
		entry.RouterName = raw.RouterName
	}
	if raw.ServiceName != "" {
		entry.ServiceName = raw.ServiceName
	}

	if raw.UserAgent != "" {
		entry.UserAgent = raw.UserAgent
	} else if raw.RequestUserAgent != "" {
		entry.UserAgent = raw.RequestUserAgent
	}

	if raw.Host != "" {
		entry.Host = raw.Host
	} else if raw.RequestHost != "" {
		entry.Host = raw.RequestHost
	}

	if raw.NodeID != "" {
		entry.NodeID = raw.NodeID
	}
	if raw.NodeName != "" {
		entry.NodeName = raw.NodeName
	}

	return entry, true
}

func resolveTraefikAccessLogPaths() []string {
	if custom := strings.TrimSpace(os.Getenv("TAKO_TRAEFIK_ACCESS_LOG")); custom != "" {
		return []string{custom}
	}
	return []string{
		"/etc/tako/traefik/access.log",
		"/var/log/traefik/access.log",
		"/etc/tako/traefik/logs/access.log",
		"/etc/tako/traefik/dynamic/access.log",
		"/etc/traefik/dynamic/access.log",
		"/etc/traefik/access.log",
		"/traefik/logs/access.log",
		"/var/log/traefik.log",
	}
}

func sanitizeTraefikToken(s string) string {
	cleaned := traefikNameSanitizer.ReplaceAllString(strings.TrimSpace(s), "-")
	return strings.ToLower(strings.Trim(cleaned, "-"))
}

func serviceAccessLogTokens(srv db.Service) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(raw string) {
		for _, cand := range []string{strings.ToLower(strings.TrimSpace(raw)), sanitizeTraefikToken(raw)} {
			if cand != "" && !seen[cand] {
				seen[cand] = true
				out = append(out, cand)
			}
		}
	}
	add(srv.Slug)
	add(srv.Name)
	return out
}

func matchesTraefikIdentifier(ident, token string) bool {
	if ident == "" || token == "" {
		return false
	}
	prefixed := "tako-app-" + token
	return ident == token ||
		ident == prefixed ||
		strings.HasPrefix(ident, token+"@") ||
		strings.HasPrefix(ident, token+"-") ||
		strings.HasPrefix(ident, prefixed+"@") ||
		strings.HasPrefix(ident, prefixed+"-")
}

func matchesServiceAccessLog(entry TraefikAccessLogEntry, serviceSlugs []string, serviceDomains []string) bool {
	svcName := strings.ToLower(strings.TrimSpace(entry.ServiceName))
	routerName := strings.ToLower(strings.TrimSpace(entry.RouterName))
	entryHost := strings.ToLower(strings.TrimSpace(entry.Host))
	if idx := strings.Index(entryHost, ":"); idx != -1 {
		entryHost = entryHost[:idx]
	}

	for _, rawSlug := range serviceSlugs {
		for _, tok := range []string{strings.ToLower(strings.TrimSpace(rawSlug)), sanitizeTraefikToken(rawSlug)} {
			if tok == "" {
				continue
			}
			if matchesTraefikIdentifier(svcName, tok) || matchesTraefikIdentifier(routerName, tok) {
				return true
			}
			if entryHost != "" && strings.HasPrefix(entryHost, tok+"-") && strings.HasSuffix(entryHost, ".sslip.io") {
				return true
			}
		}
	}

	if len(serviceDomains) > 0 && entryHost != "" {
		for _, d := range serviceDomains {
			if entryHost == strings.ToLower(strings.TrimSpace(d)) {
				return true
			}
		}
	}

	return false
}

func parseTraefikAccessLogBlob(content string, node db.Node, skipFirstLine bool) []TraefikAccessLogEntry {
	lines := strings.Split(content, "\n")
	startIdx := 0
	if skipFirstLine && len(lines) > 1 {
		startIdx = 1
	}
	var parsed []TraefikAccessLogEntry
	// Iterate in reverse (latest first)
	for i := len(lines) - 1; i >= startIdx; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if entry, ok := parseTraefikLogEntry(line, node); ok {
			parsed = append(parsed, entry)
		}
	}
	return parsed
}

// readTraefikAccessLogs returns the last requests a node logged, newest first, and whether the node
// could be read.
func readTraefikAccessLogs(ctx context.Context, orch *orchestrator.Orchestrator, node db.Node, tail int) ([]TraefikAccessLogEntry, bool) {
	read := false
	var parsed []TraefikAccessLogEntry
	seen := make(map[string]bool)
	appendUnique := func(entries []TraefikAccessLogEntry) {
		for _, e := range entries {
			key := e.RawJSON
			if key == "" {
				key = e.Timestamp + "|" + e.ClientIP + "|" + e.Method + "|" + e.Path + "|" + strconv.Itoa(e.StatusCode) + "|" + e.RouterName
			}
			if !seen[key] {
				seen[key] = true
				parsed = append(parsed, e)
			}
		}
	}

	// 1. Read local access log file if TAKO_TRAEFIK_ACCESS_LOG is explicitly configured,
	// or on leader/local nodes (or when no live agent session is connected).
	customPath := strings.TrimSpace(os.Getenv("TAKO_TRAEFIK_ACCESS_LOG"))
	agentConnected := orch != nil && node.ID != "" && orch.GetAgentSession(node.ID) != nil
	shouldCheckLocalFile := customPath != "" || node.Role == "leader" || node.ID == "" || !agentConnected
	if shouldCheckLocalFile {
		candidatePaths := resolveTraefikAccessLogPaths()
		for _, p := range candidatePaths {
			info, err := os.Stat(p)
			if err != nil || info.IsDir() || info.Size() == 0 {
				continue
			}

			f, err := os.Open(p)
			if err != nil {
				continue
			}

			const maxTailBytes = 1024 * 1024 // 1MB tail buffer
			var readBytes int64 = info.Size()
			if readBytes > maxTailBytes {
				readBytes = maxTailBytes
				_, _ = f.Seek(-maxTailBytes, io.SeekEnd)
			}

			content := make([]byte, readBytes)
			n, err := io.ReadFull(f, content)
			_ = f.Close()
			if err != nil && err != io.ErrUnexpectedEOF {
				continue
			}
			content = content[:n]

			fileEntries := parseTraefikAccessLogBlob(string(content), node, readBytes < info.Size())
			if len(fileEntries) > 0 {
				read = true
				appendUnique(fileEntries)
				break
			}
		}
	}

	// 2. Fetch live JSON access logs directly from the target node's tako-traefik container stdout/stderr.
	if agentConnected {
		fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		rawLogs, err := orch.DispatchContainerLogs(fetchCtx, node.ID, "tako-traefik", tail)
		cancel()
		if err == nil {
			read = true
			appendUnique(parseTraefikAccessLogBlob(rawLogs, node, false))
		}
	}

	sortNewestFirst(parsed)
	return parsed, read
}

func fetchTraefikAccessLogs(
	ctx context.Context,
	orch *orchestrator.Orchestrator,
	node db.Node,
	_ []db.Service,
	serviceSlugs []string,
	serviceDomains []string,
	statusFilter, methodFilter, searchFilter string,
	limit int,
) []TraefikAccessLogEntry {
	parsed, _ := readTraefikAccessLogs(ctx, orch, node, min(max(limit*10, 1000), maxAccessLogTail))

	filtered := make([]TraefikAccessLogEntry, 0)
	for _, entry := range parsed {
		if (len(serviceSlugs) > 0 || len(serviceDomains) > 0) && !matchesServiceAccessLog(entry, serviceSlugs, serviceDomains) {
			continue
		}
		if statusFilter != "" {
			switch statusFilter {
			case "2xx":
				if entry.StatusCode < 200 || entry.StatusCode >= 300 {
					continue
				}
			case "3xx":
				if entry.StatusCode < 300 || entry.StatusCode >= 400 {
					continue
				}
			case "4xx":
				if entry.StatusCode < 400 || entry.StatusCode >= 500 {
					continue
				}
			case "5xx":
				if entry.StatusCode < 500 || entry.StatusCode >= 600 {
					continue
				}
			}
		}
		if methodFilter != "" && entry.Method != methodFilter {
			continue
		}
		if searchFilter != "" {
			if !strings.Contains(strings.ToLower(entry.Path), searchFilter) &&
				!strings.Contains(strings.ToLower(entry.RouterName), searchFilter) &&
				!strings.Contains(strings.ToLower(entry.ClientIP), searchFilter) &&
				!strings.Contains(strings.ToLower(entry.ServiceName), searchFilter) &&
				!strings.Contains(strings.ToLower(entry.Host), searchFilter) &&
				!strings.Contains(strings.ToLower(entry.NodeName), searchFilter) {
				continue
			}
		}
		filtered = append(filtered, entry)
		if len(filtered) >= limit {
			break
		}
	}

	return filtered
}
