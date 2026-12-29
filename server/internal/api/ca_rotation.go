package api

import (
	"errors"
	"log"
	"net/http"

	"gettako.dev/tako/internal/config"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/pki"
)

func handleCARotation(orch *orchestrator.Orchestrator, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if orch.PKI() == nil {
			RespondError(w, http.StatusServiceUnavailable, "certificate authority not ready")
			return
		}
		ctx := r.Context()
		var err error
		switch action {
		case "start":
			err = orch.StageCARotation(ctx)
		case "finalize":
			err = orch.FinalizeCARotation(ctx)
		}
		if err != nil {
			switch {
			case errors.Is(err, pki.ErrRotationPending), errors.Is(err, pki.ErrNoRotation), errors.Is(err, orchestrator.ErrCANodesPending):
				RespondError(w, http.StatusConflict, err.Error())
			default:
				log.Printf("[tako-pki] could not %s CA rotation: %v", action, err)
				RespondError(w, http.StatusInternalServerError, "could not update CA rotation")
			}
			return
		}
		if action == "finalize" {
			if dir := config.Load().BootstrapDir; dir != "" {
				if err := orch.WriteBootstrap(ctx, dir); err != nil {
					log.Printf("[tako-pki] CA rotated but could not update local agent bootstrap: %v", err)
					w.Header().Set("X-Tako-Warning", "CA rotated. Restart the master to refresh the local agent bootstrap.")
				}
			}
		}
		if action != "" {
			_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
				Action: action + "_ca_rotation", TargetType: "cluster",
			})
		}
		state, err := orch.CARotation(ctx)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read CA rotation")
			return
		}
		RespondJSON(w, http.StatusOK, state)
	}
}
