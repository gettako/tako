package api

import (
	"context"
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
)

// NodeDiagnostics is a report to paste into an issue.
type NodeDiagnostics struct {
	Report string `json:"report"` // Markdown
}

func handleNodeDiagnostics(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if node, ok := fuguNode(w, r, orch); ok {
			RespondJSON(w, http.StatusOK, NodeDiagnostics{orch.NodeReport(r.Context(), node)})
		}
	}
}

func handleNodeIngressPorts(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return askingNode(orch, orch.IngressPorts)
}

func handleNodeDiskUsage(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return askingNode(orch, orch.DiskUsage)
}

// askingNode answers with what the agent of a node reads right now.
func askingNode[T any](orch *orchestrator.Orchestrator, ask func(context.Context, string) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, ok := fuguNode(w, r, orch)
		if !ok {
			return
		}
		if orch.GetAgentSession(node.ID) == nil {
			RespondError(w, http.StatusConflict, "this node is offline")
			return
		}
		answer, err := ask(r.Context(), node.ID)
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, answer)
	}
}
