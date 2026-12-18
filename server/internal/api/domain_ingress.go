package api

import (
	"context"
	"fmt"
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
)

// ingressNoIngress is the code of the 409 for a domain on a node without Traefik.
const ingressNoIngress = "no_ingress"

// nodeIngress returns the node's name and the ingress status its agent reports: active, disabled
// (installed with --no-traefik), degraded (Traefik is down) or "unknown" when it has not said.
func nodeIngress(ctx context.Context, orch *orchestrator.Orchestrator, nodeID string) (name, status string) {
	node, err := orch.Queries().GetNodeByID(ctx, nodeID)
	if err != nil {
		return nodeID, "unknown"
	}
	if node.IngressStatus == "" {
		return node.Name, "unknown"
	}
	return node.Name, node.IngressStatus
}

// refuseDomainWithoutIngress answers 409 and returns true when the node has no Traefik, where a
// domain could never be routed by Tako.
func refuseDomainWithoutIngress(w http.ResponseWriter, ctx context.Context, orch *orchestrator.Orchestrator, nodeID string) bool {
	name, status := nodeIngress(ctx, orch, nodeID)
	if status != "disabled" {
		return false
	}
	RespondJSON(w, http.StatusConflict, map[string]any{
		"error": fmt.Sprintf("Node %s has no ingress: it was installed with --no-traefik, so Tako cannot route domains on it. "+
			"Enable Traefik on the node (install.sh --enable-traefik), or route the hostname in the ingress that owns ports 80 and 443.", name),
		"status": http.StatusConflict,
		"code":   ingressNoIngress,
	})
	return true
}
