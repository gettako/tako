package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

// certificateRetryFile is a route file without routes. Traefik asks for each missing certificate when
// its routes change, and new content here is such a change that no visitor notices.
const certificateRetryFile = "tako-certificate-retry.yml"

func certificateRetryContent(now time.Time) string {
	return fmt.Sprintf(`# Written by Tako when someone asks for a certificate again. Nothing uses it.
http:
  middlewares:
    tako-certificate-retry:
      headers:
        customResponseHeaders:
          X-Tako-Certificate-Retry: "%d"
`, now.UnixNano())
}

// handleRetryDomainCertificate makes Traefik ask for the certificate of a domain again.
func handleRetryDomainCertificate(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		var req struct {
			RestartTraefik bool `json:"restartTraefik"`
		}
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		domain := chi.URLParam(r, "domainId")
		domains, _ := orch.Queries().ListServiceDomains(r.Context(), srv.ID)
		for _, d := range domains {
			if d.ID == domain {
				domain = d.Domain
			}
		}
		retry, err := orch.CertificateToRetry(r.Context(), srv.ID, domain)
		if errors.Is(err, orchestrator.ErrCertificateFine) {
			RespondError(w, http.StatusConflict, err.Error())
			return
		} else if err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to read the certificate")
			return
		}
		if retry.Renewal && !req.RestartTraefik {
			RespondError(w, http.StatusConflict, "Traefik renews a certificate once a day, or when it starts. Set restartTraefik to restart it now")
			return
		}
		if orch.GetAgentSession(retry.NodeID) == nil {
			RespondError(w, http.StatusServiceUnavailable, "the node of this service is offline")
			return
		}
		// Leaving the page must not stop a restart halfway.
		ctx := context.WithoutCancel(r.Context())
		if retry.Renewal {
			err = reloadTraefik(ctx, orch, retry.NodeID)
		} else {
			_, err = agentTraefikFiles(ctx, orch, retry.NodeID, traefikFilesRequest{Op: "write", Name: certificateRetryFile, Content: certificateRetryContent(time.Now())})
		}
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		orch.CheckAfterRetry(retry)
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "retry_domain_certificate",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata:   map[string]interface{}{"domain": domain, "restarted_traefik": retry.Renewal},
		})
		RespondJSON(w, http.StatusAccepted, map[string]bool{"success": true})
	}
}
