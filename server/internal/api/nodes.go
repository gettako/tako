package api

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// NodeResponse models a cluster worker or leader node, enriched with live telemetry and connection status.
type NodeResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Hostname is what the agent reports. Name starts as it and an operator may change it.
	Hostname       string            `json:"hostname,omitempty"`
	IPAddress      string            `json:"ipAddress"`
	PublicIP       string            `json:"publicIp,omitempty"`
	Role           string            `json:"role"`
	Status         string            `json:"status"`
	CPUTotalCores  int32             `json:"cpuTotalCores"`
	MemoryTotalMB  int64             `json:"memoryTotalMb"`
	DiskTotalGB    float64           `json:"diskTotalGb"`
	Usage          ResourceUsageJSON `json:"usage"`
	ServicesCount  int               `json:"servicesCount"`
	AgentConnected bool              `json:"agentConnected"`
	AgentVersion   string            `json:"agentVersion"`
	AgentCommit    string            `json:"agentCommit"`
	AgentChannel   string            `json:"agentChannel"`
	AgentBuild     string            `json:"agentBuild"` // current, behind, ahead, differs or unknown, relative to this server
	DockerVersion  string            `json:"dockerVersion"`
	OS             string            `json:"os"`
	KernelVersion  string            `json:"kernelVersion,omitempty"`
	Uptime         string            `json:"uptime"`
	LastHeartbeat  string            `json:"lastHeartbeat,omitempty"`
	// IngressStatus is active, disabled (worker without Traefik) or degraded.
	IngressStatus string `json:"ingressStatus"`
	// Draining nodes take no new deployments. Drained is set once such a node is empty.
	Draining bool `json:"draining"`
	Drained  bool `json:"drained"`
	// Fugu is running, applying, problem or unknown; absent on a node without it.
	Fugu string `json:"fugu,omitempty"`
	// Location is where the user placed the node on the map; absent until then.
	Location *NodeLocationJSON `json:"location,omitempty"`
	// Label is the name shown for the node on the map. It needs no position.
	Label string `json:"label,omitempty"`
	// LocationCountry is the ISO country code the node's public IP resolves to in the offline
	// database; empty for a private or unresolved address.
	LocationCountry string `json:"locationCountry,omitempty"`
	// LocationSource is "auto" until the user places or labels the node, then "manual".
	LocationSource string `json:"locationSource"`
}

// NodeLocationJSON is a node's position on the world map and an optional city label.
type NodeLocationJSON struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	City      string  `json:"city,omitempty"`
}

// ResourceUsageJSON represents sampled CPU, RAM, disk, and network I/O usage for a node.
type ResourceUsageJSON struct {
	CPUPercent    float64 `json:"cpuPercent"`
	MemoryUsedMB  int64   `json:"memoryUsedMb"`
	MemoryLimitMB int64   `json:"memoryLimitMb"`
	DiskUsedGB    float64 `json:"diskUsedGb,omitempty"`
	DiskTotalGB   float64 `json:"diskTotalGb,omitempty"`
	NetworkRxKBps float64 `json:"networkRxKbps,omitempty"`
	NetworkTxKBps float64 `json:"networkTxKbps,omitempty"`
}

// mapNodeToResponse converts a db.Node record to a basic NodeResponse.
func mapNodeToResponse(n db.Node) NodeResponse {
	return mapNodeToResponseEnriched(n, 0, false)
}

// mapNodeToResponseEnriched builds a NodeResponse with service counts and live agent stream status.
// agentLabel names the agent's build, or "" when the agent does not report one.
func agentLabel(n db.Node) string {
	if n.AgentCommit == "" {
		return ""
	}
	return buildinfo.Label(n.AgentChannel, n.AgentCommit)
}

func mapNodeToResponseEnriched(n db.Node, servicesCount int, agentConnected bool) NodeResponse {
	lastHB := ""
	if n.LastHeartbeat.Valid {
		lastHB = n.LastHeartbeat.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
	}

	return NodeResponse{
		ID:            n.ID,
		Name:          n.Name,
		Hostname:      n.Hostname,
		IPAddress:     n.IpAddress,
		PublicIP:      n.PublicIp,
		Role:          n.Role,
		Status:        n.Status,
		CPUTotalCores: int32(n.CpuTotalCores),
		MemoryTotalMB: n.MemoryTotalMb,
		DiskTotalGB:   n.DiskTotalGb,
		Usage: ResourceUsageJSON{
			CPUPercent:    n.CpuPercent,
			MemoryUsedMB:  n.MemoryUsedMb,
			MemoryLimitMB: n.MemoryTotalMb,
			DiskUsedGB:    n.DiskUsedGb,
			DiskTotalGB:   n.DiskTotalGb,
			NetworkRxKBps: n.NetworkRxKbps,
			NetworkTxKBps: n.NetworkTxKbps,
		},
		ServicesCount:   servicesCount,
		AgentConnected:  agentConnected,
		AgentVersion:    agentLabel(n),
		AgentCommit:     n.AgentCommit,
		AgentChannel:    n.AgentChannel,
		AgentBuild:      buildinfo.Compare(n.AgentCommit, n.AgentBuildTime),
		DockerVersion:   n.DockerVersion,
		OS:              n.Os,
		KernelVersion:   n.KernelVersion,
		Uptime:          n.Uptime,
		LastHeartbeat:   lastHB,
		IngressStatus:   n.IngressStatus,
		Draining:        n.Draining != 0,
		Location:        nodeLocation(n),
		Label:           n.LocationCity,
		LocationCountry: n.LocationCountry,
		LocationSource:  n.LocationSource,
	}
}

// nodeResponse adds what only the running orchestrator knows about a node.
func nodeResponse(ctx context.Context, orch *orchestrator.Orchestrator, n db.Node, servicesCount int) NodeResponse {
	res := mapNodeToResponseEnriched(n, servicesCount, orch.GetAgentSession(n.ID) != nil)
	if res.AgentConnected && orch.TraefikRestarting(n.ID) {
		res.IngressStatus = "restarting"
	}
	res.Drained = orch.NodeDrained(ctx, n)
	res.Fugu = orch.FuguState(ctx, n.ID)
	return res
}

func nodeLocation(n db.Node) *NodeLocationJSON {
	if !n.Latitude.Valid || !n.Longitude.Valid {
		return nil
	}
	return &NodeLocationJSON{Latitude: n.Latitude.Float64, Longitude: n.Longitude.Float64, City: n.LocationCity}
}

// serviceCountsByNode counts active services assigned to each node.
func serviceCountsByNode(ctx context.Context, orch *orchestrator.Orchestrator) map[string]int {
	counts := make(map[string]int)
	services, err := orch.Queries().ListAllServices(ctx)
	if err != nil {
		return counts
	}
	for _, s := range services {
		counts[s.NodeID]++
	}
	return counts
}

func registerNodeRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/nodes", func(r chi.Router) {
		// POST /api/v1/nodes/enroll-token
		r.With(RequireAdmin).Post("/enroll-token", func(w http.ResponseWriter, r *http.Request) {
			if orch.PKI() == nil {
				RespondError(w, http.StatusServiceUnavailable, "certificate authority not ready")
				return
			}
			// node_id binds the token to an existing node: the re-enroll path for nodes offline past cert expiry.
			boundID := r.URL.Query().Get("node_id")
			if boundID != "" {
				if _, err := orch.Queries().GetNodeByID(r.Context(), boundID); err != nil {
					RespondError(w, http.StatusNotFound, "node not found")
					return
				}
			}
			token, fingerprint, err := orch.IssueNodeEnrollment(r.Context(), boundID)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, "failed to issue enrollment token")
				return
			}
			RespondJSON(w, http.StatusOK, map[string]string{
				"token":          token,
				"ca_fingerprint": fingerprint,
			})
		})

		// POST /api/v1/nodes/server-cert/regenerate: reissue the gRPC server certificate after the
		// master's IP or domain changes. Agents pin the CA, so they keep connecting.
		r.With(RequireAdmin).Post("/server-cert/regenerate", func(w http.ResponseWriter, r *http.Request) {
			if orch.PKI() == nil {
				RespondError(w, http.StatusServiceUnavailable, "certificate authority not ready")
				return
			}
			var body struct {
				Hosts []string `json:"hosts"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sans := append([]string{"localhost", "127.0.0.1", "tako-server", orch.MasterNodeID()}, body.Hosts...)
			if err := orch.PKI().RegenerateServerCert(r.Context(), sans); err != nil {
				RespondError(w, http.StatusInternalServerError, "failed to regenerate server certificate")
				return
			}
			RespondJSON(w, http.StatusOK, map[string]string{"status": "regenerated"})
		})

		// GET /api/v1/nodes
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			nodes, err := orch.Queries().ListNodes(r.Context())
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			counts := serviceCountsByNode(r.Context(), orch)
			items := make([]NodeResponse, 0, len(nodes))
			for _, n := range nodes {
				items = append(items, nodeResponse(r.Context(), orch, n, counts[n.ID]))
			}

			RespondJSON(w, http.StatusOK, items)
		})

		// GET /api/v1/nodes/{id}
		r.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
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

			counts := serviceCountsByNode(r.Context(), orch)
			RespondJSON(w, http.StatusOK, nodeResponse(r.Context(), orch, node, counts[node.ID]))
		})

		// PATCH /api/v1/nodes/{id}
		r.With(RequireAdmin).Patch("/{id}", handleUpdateNode(orch))

		// PUT /api/v1/nodes/{id}/location sets the map position; DELETE removes it.
		r.With(RequireAdmin).Put("/{id}/location", handleSetNodeLocation(orch))
		r.With(RequireAdmin).Delete("/{id}/location", handleClearNodeLocation(orch))

		// Draining empties a node before maintenance or removal.
		r.With(RequireAdmin).Get("/{id}/drain/preview", handleDrainPreview(orch))
		r.With(RequireAdmin).Post("/{id}/drain", handleDrainNode(orch))
		r.With(RequireAdmin).Delete("/{id}/drain", handleUndrainNode(orch))

		// POST /api/v1/nodes/{id}/reboot
		r.With(RequireAdmin).Post("/{id}/reboot", handleRebootNode(orch))

		// DELETE /api/v1/nodes/{id}
		r.With(RequireAdmin).Delete("/{id}", func(w http.ResponseWriter, r *http.Request) {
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

			if node.Role == "master" || node.Role == "leader" || node.ID == orch.MasterNodeID() {
				RespondError(w, http.StatusBadRequest, "cannot delete master node: master node is required for cluster operation")
				return
			}

			// uninstall=true also cleans the machine: the agent removes its service containers, then Tako itself.
			// It runs before any database change so a failure leaves the node exactly as it was.
			uninstall := r.URL.Query().Get("uninstall") == "true"
			purge := uninstall && r.URL.Query().Get("purge") == "true"
			if uninstall {
				scope := "keep-data"
				if purge {
					scope = "purge"
				}
				if orch.GetAgentSession(id) == nil {
					RespondError(w, http.StatusConflict, "node agent is offline: it cannot be uninstalled remotely. Run the uninstaller on the machine, or detach the node")
					return
				}
				if _, err := orch.DispatchContainerActionWithResult(r.Context(), id, scope, "uninstall-node", 20*time.Second); err != nil {
					RespondError(w, http.StatusBadGateway, "agent could not start the uninstall: "+err.Error())
					return
				}
			}

			services, _ := orch.Queries().ListServicesByNode(r.Context(), id)
			force := r.URL.Query().Get("force") == "true" || uninstall
			if len(services) > 0 && !force {
				RespondError(w, http.StatusBadRequest, fmt.Sprintf("cannot delete node %s: %d service(s) are currently assigned to this node; remove services first or delete with force=true", node.Name, len(services)))
				return
			}

			// If forced, delete assigned services and cascade to their children
			if force && len(services) > 0 {
				for _, s := range services {
					_ = orch.Queries().DeleteService(r.Context(), s.ID)
				}
			}

			// Unregister any active session and revoke auth tokens for this node
			if err := orch.Queries().DeleteNode(r.Context(), id); err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			// Row deletion already invalidates the certificate; also drop its live stream.
			orch.RevokeNode(id)

			clientIP := extractRequestIP(r)
			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     nodeDeleteAuditAction(uninstall, purge),
				TargetType: "node",
				TargetID:   id,
				TargetName: node.Name,
				IPAddress:  clientIP,
			})

			orch.Bus().Publish(events.Event{
				Type: events.EventNodeStatusChanged,
				Payload: map[string]any{
					"node_id": id,
					"name":    node.Name,
					"status":  "deleted",
				},
			})

			RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
		})

		// GET /api/v1/nodes/{id}/traefik
		r.Get("/{id}/traefik", handleGetNodeTraefik(orch))

		// PUT /api/v1/nodes/{id}/traefik
		r.With(RequireAdmin).Put("/{id}/traefik", handleUpdateNodeTraefik(orch))

		// POST /api/v1/nodes/{id}/traefik/reload
		r.With(RequireAdmin).Post("/{id}/traefik/reload", handleReloadNodeTraefik(orch))

		// GET /api/v1/nodes/{id}/traefik/version
		r.Get("/{id}/traefik/version", handleNodeTraefikVersion(orch))

		// POST /api/v1/nodes/{id}/traefik/upgrade
		r.With(RequireAdmin).Post("/{id}/traefik/upgrade", handleUpgradeNodeTraefik(orch))

		// Traefik dynamic configuration files
		r.Get("/{id}/traefik/files", handleListNodeTraefikFiles(orch))
		r.Get("/{id}/traefik/files/{filename}", handleGetNodeTraefikFile(orch))
		r.With(RequireAdmin).Put("/{id}/traefik/files/{filename}", handleSaveNodeTraefikFile(orch))
		r.With(RequireAdmin).Delete("/{id}/traefik/files/{filename}", handleDeleteNodeTraefikFile(orch))

		// Traefik access logs
		r.Get("/{id}/traefik/access-logs", handleGetNodeTraefikAccessLogs(orch))

		// Image retention policy & disk cleanup
		r.Get("/{id}/fugu", handleGetNodeFugu(orch))
		r.Get("/{id}/fugu/usage", handleGetNodeFuguUsage(orch))
		r.With(RequireAdmin).Post("/{id}/fugu", handleInstallNodeFugu(orch))
		r.With(RequireAdmin).Post("/{id}/fugu/update", handleUpdateNodeFugu(orch))
		r.With(RequireAdmin).Delete("/{id}/fugu", handleRemoveNodeFugu(orch))

		r.Get("/{id}/retention", handleGetNodeRetention(orch))
		r.With(RequireAdmin).Put("/{id}/retention", handleUpdateNodeRetention(orch))
		r.Get("/{id}/disk-usage", handleNodeDiskUsage(orch))
		r.With(RequireAdmin).Post("/{id}/prune", handlePruneNodeDisk(orch))
		r.With(RequireAdmin).Get("/{id}/diagnostics", handleNodeDiagnostics(orch))
		r.With(RequireAdmin).Get("/{id}/ingress-ports", handleNodeIngressPorts(orch))
		r.Get("/{id}/deploy-limits", handleGetDeployLimits(orch))
		r.With(RequireAdmin).Put("/{id}/deploy-limits", handleSetDeployLimits(orch))
	})
}

const maxNodeName = 64

type UpdateNodeRequest struct {
	Name         *string `json:"name,omitempty"`
	IPAddress    *string `json:"ip_address,omitempty"`
	IPAddressAlt *string `json:"ipAddress,omitempty"`
	PublicIP     *string `json:"public_ip,omitempty"`
	PublicIPAlt  *string `json:"publicIp,omitempty"`
}

func handleUpdateNode(orch *orchestrator.Orchestrator) http.HandlerFunc {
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

		var req UpdateNodeRequest
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		newName := node.Name
		if req.Name != nil {
			// An empty name gives the node its hostname back.
			newName = cmp.Or(strings.TrimSpace(*req.Name), node.Hostname, node.ID)
			if utf8.RuneCountInString(newName) > maxNodeName {
				RespondError(w, http.StatusBadRequest, fmt.Sprintf("a node name has at most %d characters", maxNodeName))
				return
			}
		}

		newIP := node.IpAddress
		if req.IPAddress != nil && strings.TrimSpace(*req.IPAddress) != "" {
			newIP = strings.TrimSpace(*req.IPAddress)
		} else if req.IPAddressAlt != nil && strings.TrimSpace(*req.IPAddressAlt) != "" {
			newIP = strings.TrimSpace(*req.IPAddressAlt)
		}

		newPublicIP := node.PublicIp
		if req.PublicIP != nil {
			newPublicIP = strings.TrimSpace(*req.PublicIP)
		} else if req.PublicIPAlt != nil {
			newPublicIP = strings.TrimSpace(*req.PublicIPAlt)
		}

		_, err = orch.DB().ExecContext(r.Context(), `UPDATE nodes SET
			name = ?,
			ip_address = ?,
			public_ip = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`, newName, newIP, newPublicIP, id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, fmt.Sprintf("failed to update node: %v", err))
			return
		}

		updatedNode, err := orch.Queries().GetNodeByID(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		counts := serviceCountsByNode(r.Context(), orch)
		RespondJSON(w, http.StatusOK, nodeResponse(r.Context(), orch, updatedNode, counts[updatedNode.ID]))
	}
}

func handleRebootNode(orch *orchestrator.Orchestrator) http.HandlerFunc {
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

		clientIP := extractRequestIP(r)

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "reboot_node",
			TargetType: "node",
			TargetID:   id,
			TargetName: node.Name,
			IPAddress:  clientIP,
		})

		dispatchErr := orch.DispatchContainerAction(r.Context(), id, "host", "reboot-node")

		_ = orch.Queries().UpdateNodeStatus(r.Context(), db.UpdateNodeStatusParams{
			ID:     id,
			Status: "offline",
		})
		_, _ = orch.Queries().MarkServicesUnhealthyByNode(r.Context(), id)
		orch.Bus().Publish(events.Event{
			Type: events.EventNodeStatusChanged,
			Payload: map[string]any{
				"node_id": id,
				"name":    node.Name,
				"status":  "offline",
			},
		})

		if dispatchErr != nil && orch.GetAgentSession(id) == nil {
			RespondJSON(w, http.StatusAccepted, map[string]any{
				"success": true,
				"message": fmt.Sprintf("Node %s marked for reboot (agent session offline)", node.Name),
			})
			return
		}

		RespondJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": fmt.Sprintf("Node %s reboot signal issued successfully", node.Name),
		})
	}
}

func nodeDeleteAuditAction(uninstall, purge bool) string {
	switch {
	case purge:
		return "uninstall_node_purge"
	case uninstall:
		return "uninstall_node"
	default:
		return "delete_node"
	}
}

const maxLocationCityLen = 80

// SetNodeLocationRequest places a node on the map.
type SetNodeLocationRequest struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	City      string   `json:"city"`
}

func handleSetNodeLocation(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		node, ok := loadNodeOrRespond(w, r, orch, id)
		if !ok {
			return
		}

		var req SetNodeLocationRequest
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		// Label only: both coordinates left out keeps the current position.
		labelOnly := req.Latitude == nil && req.Longitude == nil
		if !labelOnly && (req.Latitude == nil || req.Longitude == nil) {
			RespondError(w, http.StatusBadRequest, "latitude and longitude are required together")
			return
		}
		lat, lng := node.Latitude.Float64, node.Longitude.Float64
		latOK, lngOK := node.Latitude.Valid, node.Longitude.Valid
		if !labelOnly {
			lat, lng, latOK, lngOK = *req.Latitude, *req.Longitude, true, true
		}
		if math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -90 || lat > 90 {
			RespondError(w, http.StatusBadRequest, "latitude must be between -90 and 90")
			return
		}
		if math.IsNaN(lng) || math.IsInf(lng, 0) || lng < -180 || lng > 180 {
			RespondError(w, http.StatusBadRequest, "longitude must be between -180 and 180")
			return
		}
		city := strings.TrimSpace(req.City)
		if utf8.RuneCountInString(city) > maxLocationCityLen {
			RespondError(w, http.StatusBadRequest, "city must be at most 80 characters")
			return
		}

		if err := orch.Queries().UpdateNodeLocation(r.Context(), db.UpdateNodeLocationParams{
			Latitude:     sql.NullFloat64{Float64: lat, Valid: latOK},
			Longitude:    sql.NullFloat64{Float64: lng, Valid: lngOK},
			LocationCity: city,
			ID:           id,
		}); err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to save node location")
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "node_location_set",
			TargetType: "node",
			TargetID:   id,
			TargetName: node.Name,
			IPAddress:  extractRequestIP(r),
		})
		respondNode(w, r, orch, id)
	}
}

func handleClearNodeLocation(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		node, ok := loadNodeOrRespond(w, r, orch, id)
		if !ok {
			return
		}
		if err := orch.Queries().ClearNodeLocation(r.Context(), id); err != nil {
			RespondError(w, http.StatusInternalServerError, "failed to clear node location")
			return
		}
		// Back to automatic: resolve the country again now instead of at the next heartbeat.
		orch.ResolveNodeCountryNow(r.Context(), id)
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "node_location_cleared",
			TargetType: "node",
			TargetID:   id,
			TargetName: node.Name,
			IPAddress:  extractRequestIP(r),
		})
		respondNode(w, r, orch, id)
	}
}

func loadNodeOrRespond(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, id string) (db.Node, bool) {
	node, err := orch.Queries().GetNodeByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			RespondError(w, http.StatusNotFound, "node not found")
		} else {
			RespondError(w, http.StatusInternalServerError, err.Error())
		}
		return db.Node{}, false
	}
	return node, true
}

func respondNode(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, id string) {
	node, ok := loadNodeOrRespond(w, r, orch, id)
	if !ok {
		return
	}
	counts := serviceCountsByNode(r.Context(), orch)
	RespondJSON(w, http.StatusOK, nodeResponse(r.Context(), orch, node, counts[node.ID]))
}
