package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/orchestrator"
)

func channelRefusal(w http.ResponseWriter, status int, code, msg string) {
	RespondJSON(w, status, map[string]any{"error": msg, "status": status, "code": code})
}

func registerChannelRoutes(r chi.Router, orch *orchestrator.Orchestrator, coord *otaCoordinator) {
	// GET /api/v1/system/channel: the channel this cluster runs, and for the other one whether
	// the cluster may move to it, what that costs, and the build it would install.
	r.Get("/channel", func(w http.ResponseWriter, r *http.Request) {
		running, err := runningCompat(r.Context(), orch.DB())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the database schema version: "+err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, ChannelInfo{
			Channel:         currentChannel(),
			SchemaVersion:   running.Schema,
			ProtocolVersion: running.Protocol,
			Options:         channelOptions(r.Context(), running),
		})
	})

	// POST /api/v1/system/channel: move every node to the other channel, workers first, the
	// master last. A labelled snapshot is taken first and the move stops if it cannot be.
	r.With(RequireAdmin).Post("/channel", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Channel string `json:"channel"`
			Confirm bool   `json:"confirm"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Channel != channelStable && req.Channel != channelNightly) {
			RespondError(w, http.StatusBadRequest, `channel must be "stable" or "nightly"`)
			return
		}
		if cur := coord.Current(); cur != nil && cur.State == "running" {
			channelRefusal(w, http.StatusConflict, "update_running", "an update is already running")
			return
		}
		from := currentChannel()
		if req.Channel == from {
			channelRefusal(w, http.StatusConflict, "same_channel", "this cluster already runs the "+from+" channel")
			return
		}
		if refuseUpdateWhileDeploying(w, r, orch, nil, forceRequested(r)) {
			return
		}

		// One channel for the whole cluster: a node that is away would be left on the old one.
		nodes, err := coord.host.Nodes(r.Context())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var offline []string
		for _, n := range nodes {
			if !n.Connected {
				offline = append(offline, n.Name)
			}
		}
		if len(offline) > 0 {
			channelRefusal(w, http.StatusConflict, "nodes_offline", "Every node moves together, and "+strings.Join(offline, ", ")+" is offline. Bring it back or remove it, then try again.")
			return
		}

		running, err := runningCompat(r.Context(), orch.DB())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the database schema version: "+err.Error())
			return
		}
		target, terr := switchTarget(r.Context(), req.Channel)
		opt := decideSwitch(from, req.Channel, running, target, terr)
		if !opt.Allowed {
			channelRefusal(w, http.StatusConflict, "switch_refused", opt.Reason)
			return
		}
		if opt.RequiresConfirmation && !req.Confirm {
			channelRefusal(w, http.StatusConflict, "confirmation_required", opt.Reason)
			return
		}

		if failures, err := coord.PreflightFor(r.Context(), req.Channel, nil); err != nil {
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

		label := fmt.Sprintf("before moving from %s to %s", buildinfo.Label(buildinfo.Channel, buildinfo.Commit), req.Channel)
		snap, err := takeSwitchSnapshot(r.Context(), orch, label)
		if err != nil {
			channelRefusal(w, http.StatusBadGateway, "snapshot_failed", "Could not take the snapshot that comes before a channel switch, so nothing was changed: "+err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "system_channel_switch", TargetType: "cluster", TargetID: "all", TargetName: "Tako cluster",
			IPAddress: extractRequestIP(r),
			Metadata: map[string]any{
				"from": from, "to": req.Channel, "target": target.Commit, "tag": target.Tag, "snapshotId": snap.ID,
				"schemaVersion": running.Schema, "targetSchemaVersion": target.SchemaVersion,
				"protocolVersion": running.Protocol, "targetProtocolVersion": target.ProtocolVersion,
			},
		})

		run, err := coord.StartSwitch(r.Context(), req.Channel, target.Tag, target.Commit, snap.ID, buildinfo.Commit)
		if errors.Is(err, errOTARunning) {
			channelRefusal(w, http.StatusConflict, "update_running", err.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		RespondJSON(w, http.StatusAccepted, map[string]any{"run": run})
	})
}

// takeSwitchSnapshot takes the labelled snapshot that precedes a channel switch and flushes the
// write-ahead log so it holds everything. A switch never goes ahead without it.
func takeSwitchSnapshot(ctx context.Context, orch *orchestrator.Orchestrator, label string) (*ClusterBackupSnapshot, error) {
	snap, err := ExecuteLabeledSnapshot(ctx, orch, label)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, errors.New("no snapshot was produced")
	}
	if dbConn := orch.DB(); dbConn != nil {
		_, _ = dbConn.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE);")
	}
	return snap, nil
}
