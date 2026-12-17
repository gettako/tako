package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// TraefikAccessLogEntry parses and represents a parsed Traefik HTTP edge access log record.
type TraefikAccessLogEntry struct {
	Timestamp   string  `json:"timestamp"`
	ClientIP    string  `json:"clientIp"`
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
	RawJSON     string  `json:"rawJson,omitempty"`
}

func registerIngressRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/ingress", func(r chi.Router) {
		r.Get("/access-logs", handleGetGlobalTraefikAccessLogs(orch))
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
		serviceFilterSlug := ""
		var serviceDomains []string
		if serviceID != "" {
			for _, s := range allServices {
				if s.ID == serviceID || s.Slug == serviceID {
					targetServices = append(targetServices, s)
					serviceFilterSlug = s.Slug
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
		} else {
			targetServices = allServices
		}

		aggregated := make([]TraefikAccessLogEntry, 0)
		for _, n := range targetNodes {
			var nodeServices []db.Service
			for _, s := range targetServices {
				if s.NodeID == n.ID {
					nodeServices = append(nodeServices, s)
				}
			}
			entries := generateTraefikAccessLogs(n, nodeServices, serviceFilterSlug, serviceDomains, statusFilter, methodFilter, searchFilter, limit)
			aggregated = append(aggregated, entries...)
			if len(aggregated) >= limit {
				aggregated = aggregated[:limit]
				break
			}
		}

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

		logs := generateTraefikAccessLogs(node, services, "", nil, statusFilter, methodFilter, searchFilter, limit)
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

		logs := generateTraefikAccessLogs(node, []db.Service{srv}, srv.Slug, serviceDomains, statusFilter, methodFilter, searchFilter, limit)
		RespondJSON(w, http.StatusOK, logs)
	}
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

func parseTraefikLogEntry(line string, node db.Node) (TraefikAccessLogEntry, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return TraefikAccessLogEntry{}, false
	}

	var raw rawTraefikLogJSON
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return TraefikAccessLogEntry{}, false
	}

	// Do not misattribute local access logs to another worker node if raw entry specifies node ID
	if raw.NodeID != "" && node.ID != "" && raw.NodeID != node.ID {
		return TraefikAccessLogEntry{}, false
	}

	entry := TraefikAccessLogEntry{
		NodeID:   node.ID,
		NodeName: node.Name,
		RawJSON:  line,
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

	if raw.ClientIP != "" {
		entry.ClientIP = raw.ClientIP
	} else if raw.ClientHost != "" {
		entry.ClientIP = raw.ClientHost
	} else if raw.ClientAddr != "" {
		entry.ClientIP = raw.ClientAddr
	} else {
		entry.ClientIP = "127.0.0.1"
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

func matchesServiceAccessLog(entry TraefikAccessLogEntry, serviceSlug string, serviceDomains []string) bool {
	slug := strings.ToLower(strings.TrimSpace(serviceSlug))
	if slug != "" {
		svcName := strings.ToLower(strings.TrimSpace(entry.ServiceName))
		routerName := strings.ToLower(strings.TrimSpace(entry.RouterName))
		prefixed := "tako-app-" + slug

		if svcName == slug ||
			svcName == prefixed ||
			strings.HasPrefix(svcName, slug+"@") ||
			strings.HasPrefix(svcName, prefixed+"@") ||
			strings.HasPrefix(svcName, prefixed+"-") {
			return true
		}
		if strings.Contains(routerName, prefixed) || strings.Contains(routerName, slug) {
			return true
		}
	}

	if len(serviceDomains) > 0 && entry.Host != "" {
		entryHost := strings.ToLower(strings.TrimSpace(entry.Host))
		if idx := strings.Index(entryHost, ":"); idx != -1 {
			entryHost = entryHost[:idx]
		}
		for _, d := range serviceDomains {
			if entryHost == d {
				return true
			}
		}
	}

	return false
}

func generateTraefikAccessLogs(
	node db.Node,
	services []db.Service,
	serviceFilter string,
	serviceDomains []string,
	statusFilter, methodFilter, searchFilter string,
	limit int,
) []TraefikAccessLogEntry {
	candidatePaths := resolveTraefikAccessLogPaths()

	var parsed []TraefikAccessLogEntry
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

		lines := strings.Split(string(content), "\n")
		startIdx := 0
		if readBytes < info.Size() {
			startIdx = 1 // discard potential incomplete line slice
		}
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
		if len(parsed) > 0 {
			break
		}
	}

	filtered := make([]TraefikAccessLogEntry, 0)
	for _, entry := range parsed {
		if (serviceFilter != "" || len(serviceDomains) > 0) && !matchesServiceAccessLog(entry, serviceFilter, serviceDomains) {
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
