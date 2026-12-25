package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

func newDomainResponse(d db.ServiceDomain, certs map[string]orchestrator.DomainCertificate) ServiceDomainResponse {
	res := ServiceDomainResponse{
		ID:            d.ID,
		Domain:        d.Domain,
		SSL:           d.Ssl != 0 && !orchestrator.IsWildcardDNSHost(d.Domain) && orchestrator.WhyNoCertificate(d.Domain) == "",
		Primary:       d.IsPrimary != 0,
		Port:          d.Port,
		Path:          d.Path,
		InternalPath:  d.InternalPath,
		TargetService: d.TargetService,
		CreatedAt:     d.CreatedAt.Format(time.RFC3339),
		AuthUsers:     orchestrator.DomainAuthUsernames(d),
	}
	if c, ok := certs[d.Domain]; ok {
		res.Certificate = &c
	}
	return res
}

// handleListServiceDomains returns all custom and preview domains assigned to a service.
func handleListServiceDomains(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		domainsDB, err := orch.Queries().ListServiceDomains(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		ingress := "unknown"
		if srv, err := orch.Queries().GetServiceByID(r.Context(), id); err == nil {
			_, ingress = nodeIngress(r.Context(), orch, srv.NodeID)
		}
		res := make([]ServiceDomainResponse, 0, len(domainsDB))
		certs := orch.DomainCertificates(r.Context())
		for _, d := range domainsDB {
			dom := newDomainResponse(d, certs)
			dom.Ingress = ingress
			res = append(res, dom)
		}
		RespondJSON(w, http.StatusOK, res)
	}
}

// handleCreateServiceDomain binds an additional custom domain or routing path to a service.
func handleCreateServiceDomain(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		srv, err := orch.Queries().GetServiceByID(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		if refuseDomainWithoutIngress(w, r.Context(), orch, srv.NodeID) {
			return
		}

		var req struct {
			Domain        string `json:"domain"`
			Port          int64  `json:"port"`
			Path          string `json:"path"`
			InternalPath  string `json:"internalPath"`
			TargetService string `json:"targetService"`
			SSL           *bool  `json:"ssl"`
			Primary       bool   `json:"primary"`
		}
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		req.Domain = strings.TrimSpace(strings.ToLower(req.Domain))
		if req.Domain == "" {
			RespondError(w, http.StatusBadRequest, "domain is required")
			return
		}
		if !isValidServiceDomain(req.Domain) {
			RespondError(w, http.StatusBadRequest, "invalid domain format")
			return
		}
		if req.Port < 0 || req.Port > 65535 {
			RespondError(w, http.StatusBadRequest, "invalid port: must be between 1 and 65535")
			return
		}
		if req.Port == 0 {
			req.Port = 80
		}
		target, err := orchestrator.ResolveDomainTarget(srv, req.TargetService)
		if err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		req.Path, req.InternalPath, err = normalizeDomainPaths(req.Path, req.InternalPath)
		if err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		sslVal := int64(1)
		if reason := orchestrator.WhyNoCertificate(req.Domain); reason != "" {
			if req.SSL != nil && *req.SSL {
				RespondError(w, http.StatusBadRequest, reason)
				return
			}
			sslVal = 0
		}
		if req.SSL != nil && !*req.SSL {
			sslVal = 0
		}

		existing, _ := orch.Queries().ListServiceDomains(r.Context(), id)
		isPrimary := int64(0)
		if req.Primary || len(existing) == 0 {
			isPrimary = 1
			_, _ = orch.DB().ExecContext(r.Context(), "UPDATE service_domains SET is_primary = 0 WHERE service_id = ?", id)
		}

		domID := "dom-" + randomHexID(8)
		created, err := orch.Queries().CreateServiceDomain(r.Context(), db.CreateServiceDomainParams{
			ID:              domID,
			ServiceID:       id,
			Domain:          req.Domain,
			Ssl:             sslVal,
			IsPrimary:       isPrimary,
			Port:            req.Port,
			Path:            req.Path,
			InternalPath:    req.InternalPath,
			CertificateType: "letsencrypt",
			TargetService:   target,
		})
		if err != nil {
			if isSQLiteUniqueErr(err) {
				RespondError(w, http.StatusConflict, "domain already exists")
				return
			}
			RespondError(w, http.StatusBadRequest, "failed to create domain")
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "create_service_domain",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata: map[string]interface{}{
				"domain":  req.Domain,
				"primary": isPrimary == 1,
			},
		})

		warning := applyDomainRoutes(r.Context(), orch, srv)
		name, ingress := nodeIngress(r.Context(), orch, srv.NodeID)
		if ingress == "degraded" {
			warning = fmt.Sprintf("Traefik on node %s is not running. %s will not receive traffic until it is back.", name, req.Domain)
		}

		dns := checkDomainDNS(r.Context(), created.Domain, serviceNodeIP(r.Context(), orch, srv.NodeID))

		res := newDomainResponse(created, nil)
		res.Ingress, res.Warning, res.DNS = ingress, warning, &dns
		RespondJSON(w, http.StatusCreated, res)
	}
}

// refuseUnprotecting stops a member from removing a domain that an admin put a password on. Without
// this, removing it and adding it again would take the password off. lost says which of the domains
// of the service go.
func refuseUnprotecting(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, serviceID string, lost func(db.ServiceDomain) bool) bool {
	if user, ok := GetUserFromContext(r.Context()); ok && user.Role == "admin" {
		return false
	}
	domains, err := orch.Queries().ListServiceDomains(r.Context(), serviceID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to read the domains")
		return true
	}
	for _, d := range domains {
		if d.BasicAuth != "" && lost(d) {
			RespondError(w, http.StatusForbidden, d.Domain+" is protected by a password that an admin set. Only an admin can remove it.")
			return true
		}
	}
	return false
}

func allDomains(db.ServiceDomain) bool { return true }

// handleDeleteServiceDomain unbinds a domain and removes corresponding Traefik dynamic routing rules.
func handleDeleteServiceDomain(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		domID := chi.URLParam(r, "domainId")
		srv, err := orch.Queries().GetServiceByID(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}

		if refuseUnprotecting(w, r, orch, id, func(d db.ServiceDomain) bool { return d.ID == domID }) {
			return
		}

		var wasPrimary int64
		if err := orch.DB().QueryRowContext(r.Context(), "SELECT is_primary FROM service_domains WHERE id = ? AND service_id = ?", domID, id).Scan(&wasPrimary); err != nil {
			respondDomainLookupError(w, err)
			return
		}

		_, err = orch.DB().ExecContext(r.Context(), "DELETE FROM service_domains WHERE id = ? AND service_id = ?", domID, id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		if wasPrimary == 1 {
			if _, err := orch.DB().ExecContext(r.Context(), "UPDATE service_domains SET is_primary = 1 WHERE id = (SELECT id FROM service_domains WHERE service_id = ? LIMIT 1)", id); err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "delete_service_domain",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata: map[string]interface{}{
				"domainId": domID,
			},
		})

		respondDomainChange(w, applyDomainRoutes(r.Context(), orch, srv))
	}
}

// handleSetServiceDomainPrimary designates a specific domain as the canonical primary domain.
func handleSetServiceDomainPrimary(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		domID := chi.URLParam(r, "domainId")

		var found string
		if err := orch.DB().QueryRowContext(r.Context(), "SELECT id FROM service_domains WHERE id = ? AND service_id = ?", domID, id).Scan(&found); err != nil {
			respondDomainLookupError(w, err)
			return
		}
		if _, err := orch.DB().ExecContext(r.Context(), "UPDATE service_domains SET is_primary = CASE WHEN id = ? THEN 1 ELSE 0 END WHERE service_id = ?", domID, id); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		warning := ""
		if srv, err := orch.Queries().GetServiceByID(r.Context(), id); err == nil {
			warning = applyDomainRoutes(r.Context(), orch, srv)
		}
		respondDomainChange(w, warning)
	}
}

// applyDomainRoutes sends a service's changed domains to its node. It returns what to tell the user
// when that did not work; the node gets them when it reconnects.
func applyDomainRoutes(ctx context.Context, orch *orchestrator.Orchestrator, srv db.Service) string {
	orch.RequestPlaceholderSync(srv.NodeID)
	running := srv.Status == "healthy" || srv.Status == "running" || srv.Status == "maintenance"
	if srv.Status == "stopped" || (!running && !orch.HasLiveDeployment(ctx, srv.ID)) {
		return "" // it has no routes; a start or deploy writes them
	}
	if err := orch.SyncServiceRoutes(ctx, srv.ID); err != nil {
		return "Saved, but the node did not update its routes: " + err.Error()
	}
	return ""
}

func respondDomainChange(w http.ResponseWriter, warning string) {
	res := map[string]any{"success": true}
	if warning != "" {
		res["warning"] = warning
	}
	RespondJSON(w, http.StatusOK, res)
}

func respondDomainLookupError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		RespondError(w, http.StatusNotFound, "domain not found")
		return
	}
	RespondError(w, http.StatusInternalServerError, err.Error())
}

// notInPath finds spaces, line breaks and other invisible characters. A path is written into the
// node's Traefik file, where a line break would start a line of its own.
func notInPath(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }

// normalizeDomainPaths validates a domain's routed path prefix and the path the service sees in
// its place. Both default to "/"; trailing slashes are dropped.
func normalizeDomainPaths(path, internalPath string) (string, string, error) {
	norm := func(label, p string) (string, error) {
		p = strings.TrimSpace(p)
		if p == "" {
			return "/", nil
		}
		if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "`\"?#\\") || strings.ContainsFunc(p, notInPath) {
			return "", fmt.Errorf("invalid %s: must start with / and contain no spaces, line breaks, quotes, backslashes, ? or #", label)
		}
		if p = strings.TrimRight(p, "/"); p == "" {
			return "/", nil
		}
		return p, nil
	}
	path, err := norm("path", path)
	if err != nil {
		return "", "", err
	}
	internalPath, err = norm("internalPath", internalPath)
	if err != nil {
		return "", "", err
	}
	return path, internalPath, nil
}

// serviceNodeIP is the address a domain should point at for a service on nodeID.
func serviceNodeIP(ctx context.Context, orch *orchestrator.Orchestrator, nodeID string) string {
	node, err := orch.Queries().GetNodeByID(ctx, nodeID)
	if err != nil {
		return ""
	}
	if ip := strings.TrimSpace(node.PublicIp); ip != "" {
		return ip
	}
	return strings.TrimSpace(node.IpAddress)
}

// handleCheckServiceDomainDNS looks up a domain and reports where it points compared with the
// service's node. It changes nothing.
func handleCheckServiceDomainDNS(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		var req struct {
			Domain string `json:"domain"`
		}
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		domain := strings.TrimSpace(strings.ToLower(req.Domain))
		if !isValidServiceDomain(domain) {
			RespondError(w, http.StatusBadRequest, "invalid domain format")
			return
		}
		RespondJSON(w, http.StatusOK, checkDomainDNS(r.Context(), domain, serviceNodeIP(r.Context(), orch, srv.NodeID)))
	}
}
