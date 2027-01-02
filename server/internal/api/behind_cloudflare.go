package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	db "gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// behindCloudflare has every node take the visitor's address from Cloudflare. A change runs in the
// background: it restarts the Traefik that the request of the admin may have come through.
type behindCloudflare struct {
	orch *orchestrator.Orchestrator

	mu      sync.Mutex
	running int
	nodes   map[string]cloudflareNodeState
}

type cloudflareNodeState struct {
	synced bool // the last change is through, whatever came of it
	err    string
	// restart says that traefik.yml may be changed while Traefik still runs with the old one.
	restart bool
}

type BehindCloudflareNode struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Result string `json:"result"` // done, waiting, offline or failed
	Error  string `json:"error,omitempty"`
}

type BehindCloudflareResponse struct {
	Enabled bool `json:"enabled"`
	// Outdated says that this Tako knows other networks of Cloudflare than the nodes trust.
	Outdated bool                   `json:"outdated"`
	Applying bool                   `json:"applying"`
	Nodes    []BehindCloudflareNode `json:"nodes"` // empty until an admin chose
}

func (c *behindCloudflare) registerRoutes(r chi.Router) {
	r.Get("/traefik/cloudflare", func(w http.ResponseWriter, r *http.Request) { c.respond(w, r, http.StatusOK) })
	r.With(RequireAdmin).Put("/traefik/cloudflare", c.handleSet)
}

func (c *behindCloudflare) respond(w http.ResponseWriter, r *http.Request, status int) {
	networks, chosen, err := c.orch.CloudflareNetworks(r.Context())
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	nodes, err := c.orch.Queries().ListNodes(r.Context())
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	res := BehindCloudflareResponse{
		Enabled:  len(networks) > 0,
		Outdated: len(networks) > 0 && !slices.Equal(networks, cloudflareNetworks()),
		Nodes:    []BehindCloudflareNode{},
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	res.Applying = c.running > 0
	for _, node := range nodes {
		if !chosen {
			break
		}
		n := BehindCloudflareNode{ID: node.ID, Name: node.Name, Result: "waiting"}
		switch state := c.nodes[node.ID]; {
		case state.err != "":
			n.Result, n.Error = "failed", state.err
		case state.synced:
			n.Result = "done"
		case c.orch.GetAgentSession(node.ID) == nil:
			n.Result = "offline"
		}
		res.Nodes = append(res.Nodes, n)
	}
	RespondJSON(w, status, res)
}

func (c *behindCloudflare) handleSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := DecodeJSON(r, &req); err != nil || req.Enabled == nil {
		RespondError(w, http.StatusBadRequest, "enabled must be true or false")
		return
	}
	networks := []string{}
	if *req.Enabled {
		networks = cloudflareNetworks()
	}
	nodes, err := c.orch.Queries().ListNodes(r.Context())
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := storeSetting(r.Context(), c.orch.Queries(), orchestrator.CloudflareSettingKey, map[string]any{"networks": networks}); err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = c.orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
		Action:     "set_behind_cloudflare",
		TargetType: "cluster",
		TargetName: "Behind Cloudflare",
		Metadata:   map[string]interface{}{"enabled": *req.Enabled},
	})
	ctx := context.WithoutCancel(r.Context())
	if err := c.orch.SyncAllFugu(ctx); err != nil {
		log.Printf("[tako-server] Fugu behind Cloudflare: %v", err)
	}

	c.mu.Lock()
	c.running++
	for id, state := range c.nodes {
		c.nodes[id] = cloudflareNodeState{restart: state.restart}
	}
	c.mu.Unlock()
	go func() {
		// One after the other, so that sites on different nodes are never down at the same time.
		for _, node := range nodes {
			c.sync(ctx, node)
		}
		c.mu.Lock()
		c.running--
		c.mu.Unlock()
	}()
	c.respond(w, r, http.StatusAccepted)
}

func (c *behindCloudflare) syncOnConnect(ctx context.Context, nodeID string) {
	if _, chosen, err := c.orch.CloudflareNetworks(ctx); err == nil && !chosen {
		return
	}
	node, err := c.orch.Queries().GetNodeByID(ctx, nodeID)
	if err != nil {
		log.Printf("[tako-server] Cloudflare on node %s: %v", nodeID, err)
		return
	}
	c.sync(ctx, node)
}

// sync reads the setting once it is its turn, so the last choice wins.
func (c *behindCloudflare) sync(ctx context.Context, node db.Node) {
	traefikStaticMu.Lock()
	defer traefikStaticMu.Unlock()
	c.mu.Lock()
	restart := c.nodes[node.ID].restart
	c.mu.Unlock()

	networks, _, err := c.orch.CloudflareNetworks(ctx)
	if err == nil {
		nodeCtx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		_, err = changeTraefikStatic(nodeCtx, c.orch, node, restart, func(content string) (string, bool, error) {
			updated, err := setCloudflareTrustedIPs(content, networks)
			restart = restart || updated != content
			return updated, updated != content, err
		})
	}
	if errors.Is(err, errNodeOffline) {
		return
	}
	state := cloudflareNodeState{synced: true}
	if err != nil {
		log.Printf("[tako-server] Cloudflare on node %s: %v", node.ID, err)
		state.err, state.restart = err.Error(), restart
	}
	c.mu.Lock()
	c.nodes[node.ID] = state
	c.mu.Unlock()
	if len(networks) > 0 {
		c.orch.SyncRateLimits(ctx, node.ID)
	}
}
