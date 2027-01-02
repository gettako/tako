package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/orchestrator"
)

// otaCluster is the real cluster behind the coordinator.
type otaCluster struct{ orch *orchestrator.Orchestrator }

func (c otaCluster) Nodes(ctx context.Context) ([]otaNodeInfo, error) {
	nodes, err := c.orch.Queries().ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]otaNodeInfo, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, otaNodeInfo{
			ID: n.ID, Name: n.Name, Commit: n.AgentCommit, Channel: n.AgentChannel,
			Master:    n.Role == "master" || n.Role == "leader",
			Connected: c.orch.GetAgentSession(n.ID) != nil,
		})
	}
	return out, nil
}

func (c otaCluster) Dispatch(ctx context.Context, nodeID, containerID, action string) (string, error) {
	return c.orch.DispatchContainerActionWithResult(ctx, nodeID, containerID, action, 60*time.Second)
}

// otaDataDir is where a run is kept so the restarted server can pick it up; empty when the server
// has no database file (tests, in-memory runs).
func otaDataDir() string {
	p := os.Getenv("TAKO_DB_PATH")
	if p == "" || p == ":memory:" {
		return ""
	}
	return filepath.Dir(p)
}

func registerOTARoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	coord := newOTACoordinator(otaCluster{orch}, otaDataDir())
	coord.Resume(context.Background())
	registerChannelRoutes(r, orch, coord)
	registerUpdateRoutes(r, orch, coord)
}

func registerUpdateRoutes(r chi.Router, orch *orchestrator.Orchestrator, coord *otaCoordinator) {
	// GET /api/v1/system/ota: the latest run, or null.
	r.Get("/ota", func(w http.ResponseWriter, r *http.Request) {
		RespondJSON(w, http.StatusOK, map[string]any{"run": coord.Current()})
	})

	// POST /api/v1/system/ota: update the cluster to the head of main, workers first, master last.
	r.With(RequireAdmin).Post("/ota", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			NodeIDs []string `json:"nodeIds"` // update only these nodes; empty means every node
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if cur := coord.Current(); cur != nil && cur.State == "running" {
			RespondJSON(w, http.StatusConflict, map[string]any{"error": "an update is already running", "status": http.StatusConflict, "code": "update_running"})
			return
		}
		if refuseUpdateWhileDeploying(w, r, orch, nil, forceRequested(r)) {
			return
		}
		target, tag := "", ""
		if buildinfo.Channel == "stable" {
			tag, target = latestReleaseTarget(r.Context())
			if target == "" {
				RespondError(w, http.StatusBadGateway, "could not read the latest release from GitHub")
				return
			}
		} else if target = nightlyTarget(r.Context(), buildinfo.Commit); target == "" {
			RespondError(w, http.StatusBadGateway, "could not read the latest commit on main from GitHub")
			return
		}
		pending, err := coord.Pending(r.Context(), target, buildinfo.Commit, req.NodeIDs)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(req.NodeIDs) > 0 && len(selectNodes(allNodes(r.Context(), coord), req.NodeIDs)) == 0 {
			RespondError(w, http.StatusBadRequest, "none of the selected nodes exist")
			return
		}
		if len(pending) == 0 {
			RespondJSON(w, http.StatusConflict, map[string]any{"error": "every node already runs " + cmp.Or(tag, short(target)), "status": http.StatusConflict, "code": "up_to_date"})
			return
		}
		if failures, err := coord.Preflight(r.Context(), req.NodeIDs); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		} else if len(failures) > 0 {
			RespondJSON(w, http.StatusConflict, map[string]any{
				"error":    "Not started, nothing was touched. " + describeFailures(failures),
				"status":   http.StatusConflict,
				"code":     "preflight_failed",
				"failures": failures,
			})
			return
		}

		snap, err := snapshotBeforeUpdate(r.Context(), orch, "before updating to "+cmp.Or(tag, short(target)))
		if err != nil {
			channelRefusal(w, http.StatusBadGateway, "snapshot_failed", "Could not take the snapshot that comes before an update, so nothing was changed: "+err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "system_update", TargetType: "cluster", TargetID: "all", TargetName: "Tako cluster",
			IPAddress: extractRequestIP(r),
			Metadata:  map[string]any{"mode": "ota", "target": target, "tag": tag, "snapshotId": snap.ID},
		})

		run, err := coord.StartRelease(r.Context(), tag, target, snap.ID, buildinfo.Commit, req.NodeIDs)
		if errors.Is(err, errOTARunning) {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		RespondJSON(w, http.StatusAccepted, map[string]any{"run": run})
	})
}

func allNodes(ctx context.Context, c *otaCoordinator) []otaNodeInfo {
	nodes, _ := c.host.Nodes(ctx)
	return nodes
}

func describeFailures(failures []PreflightFailure) string {
	parts := make([]string, 0, len(failures))
	for _, f := range failures {
		parts = append(parts, f.Name+": "+f.Reason)
	}
	return strings.Join(parts, "; ")
}
