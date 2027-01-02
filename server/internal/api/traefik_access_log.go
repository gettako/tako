package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	db "gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"
)

// traefikAccessLogKey stores whether Traefik writes its access log on every node: {"enabled": bool}.
// Until an admin chooses, nothing is changed and every node keeps the traefik.yml it has (#393).
const traefikAccessLogKey = "traefik_access_log"

// traefikReloadTimeout covers stopping Traefik, which waits up to 10 seconds for open requests, and
// the 5 seconds it must then keep running.
const traefikReloadTimeout = 45 * time.Second

// workerTraefikStaticLimit is the largest traefik.yml an agent writes (docker.TraefikStaticFileLimit).
const workerTraefikStaticLimit = 64 * 1024

// traefikStaticMu lets one change of traefik.yml finish on a node before the next starts.
var traefikStaticMu sync.Mutex

var (
	topLevelAccessLog    = regexp.MustCompile(`^accessLog\s*:`)
	errAccessLogByItself = errors.New("the access log in traefik.yml cannot be changed without changing other lines. Change it in the Traefik editor of this node")
)

// setTraefikAccessLogYAML turns the access log of a traefik.yml on or off by its top-level accessLog
// key alone: every other line stays as written, comments included. On adds `accessLog: {format: json}`
// where the key is missing and leaves a log the operator set up as it is. What cannot be changed that
// way is refused, never changed in other places.
func setTraefikAccessLogYAML(content string, on bool) (string, bool, error) {
	before := map[string]any{}
	if err := yaml.Unmarshal([]byte(content), &before); err != nil {
		return content, false, fmt.Errorf("traefik.yml is not valid YAML: %w", err)
	}
	if before == nil {
		before = map[string]any{}
	}
	if _, has := before["accessLog"]; has == on {
		return content, false, nil
	}

	var updated string
	if on {
		updated = content
		if updated != "" {
			if !strings.HasSuffix(updated, "\n") {
				updated += "\n"
			}
			updated += "\n"
		}
		updated += "accessLog:\n  format: json\n"
		before["accessLog"] = map[string]any{"format": "json"}
	} else {
		lines := strings.SplitAfter(content, "\n")
		start := -1
		for i, l := range lines {
			if topLevelAccessLog.MatchString(l) {
				start = i
				break
			}
		}
		if start < 0 {
			return content, false, errAccessLogByItself
		}
		// The block ends before the next line that starts in the first column, a comment there only
		// counting as part of it when more of the block follows.
		end := start
		for j := start + 1; j < len(lines); j++ {
			l := lines[j]
			switch {
			case strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#"):
				continue
			case l[0] == ' ' || l[0] == '\t':
				end = j
				continue
			}
			break
		}
		updated = strings.Join(lines[:start], "") + strings.Join(lines[end+1:], "")
		delete(before, "accessLog")
	}

	after := map[string]any{}
	if err := yaml.Unmarshal([]byte(updated), &after); err != nil {
		return content, false, errAccessLogByItself
	}
	if after == nil {
		after = map[string]any{}
	}
	if !reflect.DeepEqual(before, after) {
		return content, false, errAccessLogByItself
	}
	return updated, true, nil
}

// traefikAccessLog says whether the access log is on, and whether an admin chose that.
func traefikAccessLog(ctx context.Context, q *db.Queries) (on, chosen bool, err error) {
	setting, err := q.GetSetting(ctx, traefikAccessLogKey)
	if errors.Is(err, sql.ErrNoRows) {
		return true, false, nil
	}
	if err != nil {
		return true, false, err
	}
	var v struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(setting.Value), &v); err != nil {
		return true, false, fmt.Errorf("the stored access log setting is unreadable: %w", err)
	}
	return v.Enabled, true, nil
}

func readTraefikStatic(ctx context.Context, orch *orchestrator.Orchestrator, node db.Node) (string, error) {
	if isMasterNode(orch, node) {
		raw, err := os.ReadFile(filepath.Join(consoleTraefikDir, "traefik.yml"))
		return string(raw), err
	}
	files, err := agentTraefikFiles(ctx, orch, node.ID, traefikFilesRequest{Op: "read", Name: "traefik.yml"})
	if err != nil {
		return "", err
	}
	return files[0].Content, nil
}

func writeTraefikStatic(ctx context.Context, orch *orchestrator.Orchestrator, node db.Node, content string) error {
	if isMasterNode(orch, node) {
		// In place: Traefik mounts the file itself.
		return os.WriteFile(filepath.Join(consoleTraefikDir, "traefik.yml"), []byte(content), 0o644)
	}
	_, err := agentTraefikFiles(ctx, orch, node.ID, traefikFilesRequest{Op: "write", Name: "traefik.yml", Content: content})
	return err
}

// reloadTraefik restarts Traefik on a node so it reads traefik.yml again. It fails when Traefik does
// not keep running.
func reloadTraefik(ctx context.Context, orch *orchestrator.Orchestrator, nodeID string) error {
	if orch.GetAgentSession(nodeID) == nil {
		return errNodeOffline
	}
	_, err := orch.DispatchContainerActionWithResult(ctx, nodeID, "tako-traefik", "reload-traefik", traefikReloadTimeout)
	if err != nil && strings.HasPrefix(err.Error(), "unsupported action") {
		return errors.New("the agent on this node is too old to restart Traefik and check it. Update the agent first")
	}
	return err
}

// changeTraefikStatic edits traefik.yml of a node and restarts Traefik there when the file changed, or
// when restart says that an earlier change still needs it. A node that is offline is left alone: it
// gets the change when it connects again.
func changeTraefikStatic(ctx context.Context, orch *orchestrator.Orchestrator, node db.Node, restart bool, edit func(string) (string, bool, error)) (bool, error) {
	if orch.GetAgentSession(node.ID) == nil {
		return false, errNodeOffline
	}
	content, err := readTraefikStatic(ctx, orch, node)
	if err != nil {
		return false, err
	}
	updated, changed, err := edit(content)
	if err != nil || (!changed && !restart) {
		return false, err
	}
	if changed {
		if err := writeTraefikStatic(ctx, orch, node, updated); err != nil {
			return false, err
		}
	}
	finish := orch.BeginTraefikRestart(node.ID)
	err = reloadTraefik(ctx, orch, node.ID)
	finish(ctx, err == nil)
	return true, err
}

func syncTraefikAccessLog(ctx context.Context, orch *orchestrator.Orchestrator, node db.Node, on bool) (bool, error) {
	return changeTraefikStatic(ctx, orch, node, false, func(content string) (string, bool, error) {
		return setTraefikAccessLogYAML(content, on)
	})
}

// syncTraefikAccessLogOnConnect brings a node that connects in line with the access log setting, once
// an admin chose one.
func syncTraefikAccessLogOnConnect(ctx context.Context, orch *orchestrator.Orchestrator, nodeID string) {
	on, chosen, err := traefikAccessLog(ctx, orch.Queries())
	if err != nil {
		log.Printf("[tako-server] access log of node %s: %v", nodeID, err)
		return
	}
	if !chosen {
		return
	}
	node, err := orch.Queries().GetNodeByID(ctx, nodeID)
	if err != nil {
		log.Printf("[tako-server] access log of node %s: %v", nodeID, err)
		return
	}
	traefikStaticMu.Lock()
	defer traefikStaticMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if changed, err := syncTraefikAccessLog(ctx, orch, node, on); err != nil {
		log.Printf("[tako-server] access log of node %s: %v", nodeID, err)
	} else if changed {
		log.Printf("[tako-server] access log of node %s turned %s", nodeID, onOff(on))
	}
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// TraefikAccessLogNode is what a change of the access log did on one node.
type TraefikAccessLogNode struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Result string `json:"result"` // changed, unchanged, offline or failed
	Error  string `json:"error,omitempty"`
}

type TraefikAccessLogResponse struct {
	Enabled bool                   `json:"enabled"`
	Nodes   []TraefikAccessLogNode `json:"nodes,omitempty"`
}

func registerTraefikAccessLogRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Get("/traefik/access-log", func(w http.ResponseWriter, r *http.Request) {
		on, _, err := traefikAccessLog(r.Context(), orch.Queries())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, TraefikAccessLogResponse{Enabled: on})
	})
	r.With(RequireAdmin).Put("/traefik/access-log", handleSetTraefikAccessLog(orch))
}

func handleSetTraefikAccessLog(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if err := DecodeJSON(r, &req); err != nil || req.Enabled == nil {
			RespondError(w, http.StatusBadRequest, "enabled must be true or false")
			return
		}
		on := *req.Enabled
		nodes, err := orch.Queries().ListNodes(r.Context())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		traefikStaticMu.Lock()
		defer traefikStaticMu.Unlock()
		if _, err := storeSetting(r.Context(), orch.Queries(), traefikAccessLogKey, map[string]any{"enabled": on}); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "set_traefik_access_log",
			TargetType: "cluster",
			TargetName: "Traefik access log",
			Metadata:   map[string]interface{}{"enabled": on},
		})

		// One node after the other, so sites on different nodes are never down at the same time. A
		// request that is cut off does not leave the rest half done.
		ctx := context.WithoutCancel(r.Context())
		res := TraefikAccessLogResponse{Enabled: on, Nodes: make([]TraefikAccessLogNode, 0, len(nodes))}
		for _, node := range nodes {
			n := TraefikAccessLogNode{ID: node.ID, Name: node.Name, Result: "unchanged"}
			nodeCtx, cancel := context.WithTimeout(ctx, time.Minute)
			changed, err := syncTraefikAccessLog(nodeCtx, orch, node, on)
			cancel()
			switch {
			case errors.Is(err, errNodeOffline):
				n.Result, n.Error = "offline", "it gets the change when it connects again"
			case err != nil:
				n.Result, n.Error = "failed", err.Error()
			case changed:
				n.Result = "changed"
			}
			res.Nodes = append(res.Nodes, n)
		}
		RespondJSON(w, http.StatusOK, res)
	}
}

func handleReloadNodeTraefik(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, err := orch.Queries().GetNodeByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "node not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		err = reloadTraefik(r.Context(), orch, node.ID)
		if !errors.Is(err, errNodeOffline) { // a restart that was asked for, whatever came of it
			metadata := map[string]interface{}{}
			if err != nil {
				metadata["error"] = err.Error()
			}
			auditTraefikFile(r.Context(), orch, node, "reload_node_traefik", metadata)
		}
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, map[string]any{"reloaded": true, "message": "Traefik restarted and kept running"})
	}
}
