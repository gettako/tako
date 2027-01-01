package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

// envVarInput is one variable of a save request. The API spec once called the flag is_secret, so
// that name still works: ignoring it would store the client's secrets in plain text.
type envVarInput struct {
	Key      string
	Value    string
	IsSecret bool
}

func (v *envVarInput) UnmarshalJSON(data []byte) error {
	var raw struct {
		Key         string `json:"key"`
		Value       string `json:"value"`
		IsSecret    bool   `json:"isSecret"`
		IsSecretOld bool   `json:"is_secret"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*v = envVarInput{Key: raw.Key, Value: raw.Value, IsSecret: raw.IsSecret || raw.IsSecretOld}
	return nil
}

// errInvalidEnv marks a save request the client has to correct.
var errInvalidEnv = errors.New("invalid environment variables")

// refuseCiphertext keeps a client from storing an encrypted value, from a snapshot for example, as
// a plain variable: reading that variable would decrypt it.
func refuseCiphertext(key, value string) error {
	if strings.HasPrefix(value, "enc:v1:") {
		return fmt.Errorf("%w: the value of %s is encrypted, enter the real one", errInvalidEnv, key)
	}
	return nil
}

// prepareEnvVars checks a save request and returns the rows to store, with secrets encrypted. A
// value sent back as the mask keeps what is stored, whether or not it was marked secret: lists also
// mask plain variables with a password-like name.
func prepareEnvVars(vars []envVarInput, stored map[string]envVarInput) ([]envVarInput, error) {
	seen := make(map[string]bool, len(vars))
	out := make([]envVarInput, 0, len(vars))
	for _, v := range vars {
		if v.Key == "" {
			continue
		}
		if seen[v.Key] {
			return nil, fmt.Errorf("%w: %s is set twice", errInvalidEnv, v.Key)
		}
		seen[v.Key] = true

		if err := refuseCiphertext(v.Key, v.Value); err != nil {
			return nil, err
		}
		if v.Value == secretMask {
			old, ok := stored[v.Key]
			if !ok {
				return nil, fmt.Errorf("%w: %s has no stored value to keep, enter its value", errInvalidEnv, v.Key)
			}
			if old.IsSecret {
				out = append(out, old)
				continue
			}
			plain, err := security.Decrypt(old.Value)
			if err != nil {
				return nil, fmt.Errorf("read the stored value of %s: %w", v.Key, err)
			}
			v.Value = plain
		}
		if v.IsSecret {
			enc, err := security.Encrypt(v.Value)
			if err != nil {
				return nil, fmt.Errorf("encrypt %s: %w", v.Key, err)
			}
			v.Value = enc
		}
		out = append(out, v)
	}
	return out, nil
}

// saveServiceEnvVars replaces the variables of a service, all of them or none.
func saveServiceEnvVars(ctx context.Context, orch *orchestrator.Orchestrator, serviceID string, vars []envVarInput) ([]db.ServiceEnvVar, error) {
	existing, err := orch.Queries().ListServiceEnvVars(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	stored := make(map[string]envVarInput, len(existing))
	for _, ev := range existing {
		stored[ev.Key] = envVarInput{ev.Key, ev.Value, ev.IsSecret == 1}
	}
	rows, err := prepareEnvVars(vars, stored)
	if err != nil {
		return nil, err
	}
	saved := make([]db.ServiceEnvVar, 0, len(rows))
	err = inTx(ctx, orch, func(q *db.Queries) error {
		if err := q.DeleteServiceEnvVars(ctx, serviceID); err != nil {
			return err
		}
		for _, v := range rows {
			ev, err := q.CreateServiceEnvVar(ctx, db.CreateServiceEnvVarParams{
				ID: "env-" + randomHexID(8), ServiceID: serviceID, Key: v.Key, Value: v.Value, IsSecret: boolToInt(v.IsSecret),
			})
			if err != nil {
				return fmt.Errorf("store %s: %w", v.Key, err)
			}
			saved = append(saved, ev)
		}
		return nil
	})
	return saved, err
}

// saveProjectEnvVars replaces the shared variables of a project, all of them or none.
func saveProjectEnvVars(ctx context.Context, orch *orchestrator.Orchestrator, projectID string, vars []envVarInput) ([]db.ProjectEnvVar, error) {
	existing, err := orch.Queries().ListProjectEnvVars(ctx, projectID)
	if err != nil {
		return nil, err
	}
	stored := make(map[string]envVarInput, len(existing))
	for _, ev := range existing {
		stored[ev.Key] = envVarInput{ev.Key, ev.Value, ev.IsSecret == 1}
	}
	rows, err := prepareEnvVars(vars, stored)
	if err != nil {
		return nil, err
	}
	saved := make([]db.ProjectEnvVar, 0, len(rows))
	err = inTx(ctx, orch, func(q *db.Queries) error {
		if err := q.DeleteProjectEnvVars(ctx, projectID); err != nil {
			return err
		}
		for _, v := range rows {
			ev, err := q.CreateProjectEnvVar(ctx, db.CreateProjectEnvVarParams{
				ID: "penv-" + randomHexID(8), ProjectID: projectID, Key: v.Key, Value: v.Value, IsSecret: boolToInt(v.IsSecret),
			})
			if err != nil {
				return fmt.Errorf("store %s: %w", v.Key, err)
			}
			saved = append(saved, ev)
		}
		return nil
	})
	return saved, err
}

func inTx(ctx context.Context, orch *orchestrator.Orchestrator, fn func(q *db.Queries) error) error {
	tx, err := orch.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(orch.Queries().WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func respondEnvError(w http.ResponseWriter, err error) {
	if errors.Is(err, errInvalidEnv) {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	RespondError(w, http.StatusInternalServerError, "could not save the environment variables: "+err.Error())
}

// redeployForEnv redeploys a deployed service so new variables reach its containers, and says in a
// response header whether it did. A stopped service or one in maintenance gets them on its next deploy.
// It returns what to tell the user when the variables are saved but the redeploy did not start, and
// puts that in a header too: the list of variables has no room for it.
func redeployForEnv(w http.ResponseWriter, ctx context.Context, orch *orchestrator.Orchestrator, srv db.Service) string {
	should := false
	if srv.MaintenanceMode == 0 && srv.Status != "stopped" && srv.Status != "maintenance" {
		switch srv.Status {
		case "healthy", "unhealthy", "degraded", "running":
			should = true
		default:
			if deps, err := orch.Queries().ListDeploymentsByService(ctx, srv.ID); err == nil {
				for _, d := range deps {
					if d.Status == "live" || d.Status == "healthy" {
						should = true
						break
					}
				}
			}
		}
	}
	triggered, warning := "false", ""
	if should {
		if _, err := orch.TriggerEnvRedeploy(ctx, srv.ID); err != nil {
			warning = "Saved, but the running containers keep the old variables because the redeploy did not start: " + err.Error()
			w.Header().Set("X-Tako-Redeploy-Error", warning)
		} else {
			triggered = "true"
		}
	}
	w.Header().Set("X-Tako-Redeploy-Triggered", triggered)
	return warning
}
