// Package api implements the HTTP REST API and Server-Sent Events (SSE) router for Tako master,
// providing handlers for authentication, services, deployments, metrics, nodes, and Traefik config.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// HealthResponse represents health check status for load balancers.
type HealthResponse struct {
	Status   string `json:"status"`
	Database string `json:"database"`
}

// PingResponse represents basic ping response payload.
type PingResponse struct {
	Message string `json:"message"`
}

// clientIPMiddleware injects the resolved client IP into the request context for audit logging.
func clientIPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := extractRequestIP(r)
		ctx := context.WithValue(r.Context(), orchestrator.ClientIPContextKey, ip)
		ctx = context.WithValue(ctx, "client_ip", ip)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// NewRouter constructs and configures Chi router with middleware, public health checks, and API endpoints.
func NewRouter(db *sql.DB, orch *orchestrator.Orchestrator) http.Handler {
	r := chi.NewRouter()
	cloudflare := &behindCloudflare{orch: orch, nodes: map[string]cloudflareNodeState{}}
	orch.OnAgentConnect(func(ctx context.Context, nodeID string) {
		syncTraefikAccessLogOnConnect(ctx, orch, nodeID)
		cloudflare.syncOnConnect(ctx, nodeID)
	})

	r.Use(middleware.RequestID)
	r.Use(corsMiddleware)
	r.Use(clientIPMiddleware)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(limitBody)
	r.Use(refuseOtherSites)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		status := "ok"
		dbStatus := "connected"
		statusCode := http.StatusOK

		if err := db.PingContext(r.Context()); err != nil {
			status = "unhealthy"
			dbStatus = "disconnected"
			statusCode = http.StatusServiceUnavailable
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_ = json.NewEncoder(w).Encode(HealthResponse{
			Status:   status,
			Database: dbStatus,
		})
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/ping", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(PingResponse{
				Message: "pong",
			})
		})

		if orch != nil {
			registerPublicGitHubRoutes(r, orch)
			registerAuthRoutes(r, orch)
			// Outside the session check: the ticket in the request says who opens it.
			r.Method(http.MethodGet, "/services/{id}/terminal", handleServiceTerminal(orch))

			r.Group(func(r chi.Router) {
				r.Use(Authenticate(orch))

				registerNodeRoutes(r, orch)
				registerYAMLRoutes(r)
				registerTraefikAccessLogRoutes(r, orch)
				cloudflare.registerRoutes(r)
				registerEventsRoutes(r, orch)
				registerServiceRoutes(r, orch)
				registerDeploymentRoutes(r, orch)
				registerProjectRoutes(r, orch)
				registerAuditLogRoutes(r, orch)
				registerSettingsRoutes(r, orch)
				registerMetricsRoutes(r, orch)
				registerGitHubRoutes(r, orch)
				registerBackupRoutes(r, orch)
				registerAlertRoutes(r, orch)
				registerSystemRoutes(r, db, orch)
				registerRegistryRoutes(r, orch)
				registerCronRoutes(r, orch)
				registerIngressRoutes(r, orch)
				r.Get("/fugu", handleGetFugu(orch))
				r.With(RequireAdmin).Put("/fugu", handleSetFugu(orch))
				r.Get("/fugu/services", handleListFuguServices(orch))
				r.Get("/fugu/rules", handleListFuguRules(orch))
				r.With(RequireAdmin).Post("/fugu/rules", handleSaveFuguRule(orch))
				r.With(RequireAdmin).Put("/fugu/rules/order", handleOrderFuguRules(orch))
				r.With(RequireAdmin).Put("/fugu/rules/{rule}", handleSaveFuguRule(orch))
				r.With(RequireAdmin).Delete("/fugu/rules/{rule}", handleRemoveFuguRule(orch))
				r.Get("/fugu/shared-bans", handleGetFuguSharing(orch))
				r.With(RequireAdmin).Put("/fugu/shared-bans", handleSetFuguSharing(orch))
				r.With(RequireAdmin).Delete("/fugu/shared-bans/{ban}", handleLiftSharedFuguBan(orch))
				r.With(RequireAdmin).Post("/fugu/events/forget", handleForgetFuguAddress(orch))
				r.Post("/fugu/address", handleGetFuguAddress(orch))
				r.Get("/fugu/sources", handleListFuguSources(orch))
				r.Post("/fugu/address/reputation", handleGetFuguReputation(orch))
				r.Get("/fugu/events", handleListFuguEvents(orch))
				r.Get("/fugu/hours", handleListFuguHours(orch))
				r.Get("/fugu/countries", handleListFuguCountries(orch))
				registerTakoProRoutes(r, orch)
			})
		}
	})

	return r
}
