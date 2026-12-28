package api

import (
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
