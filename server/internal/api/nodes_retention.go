package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// NodeRetentionPolicyResponse represents image and cache retention thresholds for a node.
type NodeRetentionPolicyResponse struct {
	NodeID                    string  `json:"nodeId"`
	KeepImageVersions         int64   `json:"keepImageVersions"`
	AutoPruneThresholdPercent float64 `json:"autoPruneThresholdPercent"`
	PruneBuildCache           bool    `json:"pruneBuildCache"`
	UpdatedAt                 string  `json:"updatedAt"`
}

// UpdateNodeRetentionPolicyRequest specifies updated limits for image retention and auto-pruning.
type UpdateNodeRetentionPolicyRequest struct {
	KeepImageVersions         *int64   `json:"keepImageVersions,omitempty"`
	AutoPruneThresholdPercent *float64 `json:"autoPruneThresholdPercent,omitempty"`
	PruneBuildCache           *bool    `json:"pruneBuildCache,omitempty"`
}

// PruneNodeDiskRequest parameters for triggering an immediate Docker disk cleanup pass.
type PruneNodeDiskRequest struct {
	All             bool `json:"all,omitempty"`
	PruneBuildCache bool `json:"pruneBuildCache,omitempty"`
}

// PruneNodeDiskResponse carries the agent's own report of what the prune removed.
type PruneNodeDiskResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

func handleGetNodeRetention(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		_, err := orch.Queries().GetNodeByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "node not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		policy, err := orch.Queries().GetNodeRetentionPolicy(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondJSON(w, http.StatusOK, NodeRetentionPolicyResponse{
					NodeID:                    id,
					KeepImageVersions:         3,
					AutoPruneThresholdPercent: 85.0,
					PruneBuildCache:           true,
					UpdatedAt:                 time.Now().UTC().Format(time.RFC3339),
				})
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		RespondJSON(w, http.StatusOK, NodeRetentionPolicyResponse{
			NodeID:                    policy.NodeID,
			KeepImageVersions:         policy.KeepImageVersions,
			AutoPruneThresholdPercent: policy.AutoPruneThresholdPercent,
			PruneBuildCache:           policy.PruneBuildCache == 1,
			UpdatedAt:                 policy.UpdatedAt.Format(time.RFC3339),
		})
	}
}

func handleUpdateNodeRetention(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		_, err := orch.Queries().GetNodeByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "node not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		var req UpdateNodeRetentionPolicyRequest
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		keep := int64(3)
		if req.KeepImageVersions != nil && *req.KeepImageVersions > 0 {
			keep = *req.KeepImageVersions
		}
		threshold := 85.0
		if req.AutoPruneThresholdPercent != nil && *req.AutoPruneThresholdPercent >= 10 && *req.AutoPruneThresholdPercent <= 99 {
			threshold = *req.AutoPruneThresholdPercent
		}
		pruneCache := int64(1)
		if req.PruneBuildCache != nil && !*req.PruneBuildCache {
			pruneCache = 0
		}

		updated, err := orch.Queries().UpsertNodeRetentionPolicy(r.Context(), db.UpsertNodeRetentionPolicyParams{
			NodeID:                    id,
			KeepImageVersions:         keep,
			AutoPruneThresholdPercent: threshold,
			PruneBuildCache:           pruneCache,
		})
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		RespondJSON(w, http.StatusOK, NodeRetentionPolicyResponse{
			NodeID:                    updated.NodeID,
			KeepImageVersions:         updated.KeepImageVersions,
			AutoPruneThresholdPercent: updated.AutoPruneThresholdPercent,
			PruneBuildCache:           updated.PruneBuildCache == 1,
			UpdatedAt:                 updated.UpdatedAt.Format(time.RFC3339),
		})
	}
}

func handlePruneNodeDisk(orch *orchestrator.Orchestrator) http.HandlerFunc {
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

		// Without a request body the node's stored retention policy decides about the build cache.
		var req PruneNodeDiskRequest
		if DecodeJSON(r, &req) != nil {
			req = PruneNodeDiskRequest{PruneBuildCache: true}
			if policy, perr := orch.Queries().GetNodeRetentionPolicy(r.Context(), id); perr == nil {
				req.PruneBuildCache = policy.PruneBuildCache == 1
			}
		}
		action := "prune"
		if req.PruneBuildCache {
			action = "prune-build-cache"
		}

		// A failed prune is reported as failed; success carries what the agent says it removed.
		report, err := orch.DispatchContainerActionWithResult(r.Context(), id, "tako-agent", action, 2*time.Minute)
		if err != nil {
			RespondError(w, http.StatusBadGateway, "The agent did not prune the disk: "+err.Error())
			return
		}

		clientIP := extractRequestIP(r)
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "prune_node_disk",
			TargetType: "node",
			TargetID:   id,
			TargetName: node.Name,
			IPAddress:  clientIP,
		})

		RespondJSON(w, http.StatusOK, PruneNodeDiskResponse{
			Success: true,
			Message: fmt.Sprintf("%s: %s", node.Name, report),
		})
	}
}
