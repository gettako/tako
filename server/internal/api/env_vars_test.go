package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

const envMask = "••••••••"

// storedEnv returns the decrypted variables of a service, secrets marked with a leading "*".
func storedEnv(t *testing.T, orch *orchestrator.Orchestrator, id string) map[string]string {
	t.Helper()
	rows, err := orch.Queries().ListServiceEnvVars(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, ev := range rows {
		plain, err := security.Decrypt(ev.Value)
		if err != nil {
			t.Fatal(err)
		}
		if ev.IsSecret == 1 {
			if plain == ev.Value {
				t.Errorf("secret %s is stored in plain text", ev.Key)
			}
			plain = "*" + plain
		}
		out[ev.Key] = plain
	}
	return out
}

func TestSaveEnvVars(t *testing.T) {
	h, orch := setupTestRouter(t)
	seedService(t, orch, "svc")
	const path = "/api/v1/services/svc/env"

	if code, body := request(h, http.MethodPut, path, `[{"key":"DB_PASSWORD","value":"hunter2"},{"key":"TOKEN","value":"old","is_secret":true}]`); code != http.StatusOK {
		t.Fatalf("save = %d %s", code, body)
	}
	if got := storedEnv(t, orch, "svc"); got["DB_PASSWORD"] != "hunter2" || got["TOKEN"] != "*old" {
		t.Fatalf("stored = %v", got)
	}

	// The mask keeps a value whatever flag comes with it, and never becomes the value.
	for _, body := range []string{
		`[{"key":"DB_PASSWORD","value":"` + envMask + `"},{"key":"TOKEN","value":"` + envMask + `","isSecret":true}]`,
		`[{"key":"DB_PASSWORD","value":"` + envMask + `","isSecret":true},{"key":"TOKEN","value":"` + envMask + `"}]`,
	} {
		if code, res := request(h, http.MethodPut, path, body); code != http.StatusOK || strings.Contains(res, "old") {
			t.Fatalf("save with masks = %d %s", code, res)
		}
		if got := storedEnv(t, orch, "svc"); strings.TrimPrefix(got["DB_PASSWORD"], "*") != "hunter2" || got["TOKEN"] != "*old" {
			t.Fatalf("after a masked save, stored = %v", got)
		}
	}

	// A refused save changes nothing.
	for _, body := range []string{
		`[{"key":"TOKEN","value":"a","isSecret":true},{"key":"TOKEN","value":"b","isSecret":true}]`,
		`[{"key":"RENAMED","value":"` + envMask + `","isSecret":true}]`,
	} {
		if code, res := request(h, http.MethodPut, path, body); code != http.StatusBadRequest {
			t.Errorf("save %s = %d %s, want 400", body, code, res)
		}
		if code, res := request(h, http.MethodPatch, "/api/v1/services/svc", `{"envVars":`+body+`}`); code != http.StatusBadRequest {
			t.Errorf("patch %s = %d %s, want 400", body, code, res)
		}
		if got := storedEnv(t, orch, "svc"); len(got) != 2 || got["TOKEN"] != "*old" {
			t.Errorf("a refused save left %v", got)
		}
	}
}

// No request may turn a stored secret into a plain variable with the same value.
func TestSecretStaysSecret(t *testing.T) {
	h, orch := setupTestRouter(t)
	seedService(t, orch, "svc")
	const service, project = "/api/v1/services/svc", "/api/v1/projects/proj-svc/env"
	const url = "postgres://user:hunter2@db/app"

	// A plain variable becomes a secret without sending its value again.
	if code, body := request(h, http.MethodPut, service+"/env", `[{"key":"DATABASE_URL","value":"`+url+`"}]`); code != http.StatusOK {
		t.Fatalf("save = %d %s", code, body)
	}
	if code, body := request(h, http.MethodPut, service+"/env", `[{"key":"DATABASE_URL","value":"`+envMask+`","isSecret":true}]`); code != http.StatusOK || strings.Contains(body, "hunter2") {
		t.Fatalf("make it a secret = %d %s", code, body)
	}
	if got := storedEnv(t, orch, "svc"); got["DATABASE_URL"] != "*"+url {
		t.Fatalf("stored = %v", got)
	}

	rows, err := orch.Queries().ListServiceEnvVars(context.Background(), "svc")
	if err != nil {
		t.Fatal(err)
	}
	// The encrypted value is in every snapshot. Stored as a plain variable, it would be decrypted when read.
	for name, res := range map[string][3]string{
		"service": {http.MethodPut, service + "/env", `[{"key":"X","value":"` + rows[0].Value + `"}]`},
		"patch":   {http.MethodPatch, service, `{"envVars":[{"key":"X","value":"` + rows[0].Value + `"}]}`},
		"project": {http.MethodPost, project, `[{"key":"X","value":"` + rows[0].Value + `"}]`},
		"create":  {http.MethodPost, "/api/v1/services", `{"projectId":"proj-svc","nodeId":"node-svc","name":"x","slug":"x","type":"app","image":"nginx","ports":[80],"environmentVars":{"X":"` + rows[0].Value + `"}}`},
	} {
		if code, body := request(h, res[0], res[1], res[2]); code != http.StatusBadRequest || !strings.Contains(body, "is encrypted") {
			t.Errorf("%s with an encrypted value = %d %s, want 400", name, code, body)
		}
	}

	if code, body := request(h, http.MethodPut, service+"/env", `[{"key":"DATABASE_URL","value":"`+envMask+`","isSecret":false}]`); code != http.StatusOK || strings.Contains(body, "hunter2") {
		t.Errorf("make it plain = %d %s", code, body)
	}
	if got := storedEnv(t, orch, "svc"); got["DATABASE_URL"] != "*"+url {
		t.Errorf("stored = %v, want the secret unchanged", got)
	}
}

func TestPatchEnvVarsRedeploys(t *testing.T) {
	h, orch := setupTestRouter(t)
	seedService(t, orch, "svc")
	if err := orch.Queries().UpdateServiceStatus(context.Background(), db.UpdateServiceStatusParams{ID: "svc", Status: "healthy"}); err != nil {
		t.Fatal(err)
	}
	if code, body := request(h, http.MethodPatch, "/api/v1/services/svc", `{"envVars":[{"key":"A","value":"1"}]}`); code != http.StatusOK {
		t.Fatalf("patch = %d %s", code, body)
	}
	deps, err := orch.Queries().ListDeploymentsByService(context.Background(), "svc")
	if err != nil || len(deps) != 1 {
		t.Fatalf("deployments after the patch = %v %v, want one", deps, err)
	}
}

func TestCreateServiceStoresEnvVars(t *testing.T) {
	h, orch := setupTestRouter(t)
	seedService(t, orch, "svc")
	create := func(slug, env string) (int, string) {
		return request(h, http.MethodPost, "/api/v1/services", `{"projectId":"proj-svc","nodeId":"node-svc","name":"`+slug+`","slug":"`+slug+`","type":"app","image":"nginx","ports":[80],`+env+`}`)
	}
	code, body := create("web", `"envVars":[{"key":"MODE","value":"prod","isSecret":false},{"key":"TOKEN","value":"shh","isSecret":true}]`)
	if code != http.StatusCreated || strings.Contains(body, "shh") {
		t.Fatalf("create = %d %s", code, body)
	}
	var created struct{ ID string }
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	if got := storedEnv(t, orch, created.ID); got["MODE"] != "prod" || got["TOKEN"] != "*shh" {
		t.Errorf("stored = %v", got)
	}
	if code, body := create("web2", `"envVars":[{"key":"A","value":"1"},{"key":"A","value":"2"}]`); code != http.StatusBadRequest {
		t.Errorf("create with a duplicate = %d %s, want 400", code, body)
	}
}

func TestProjectEnvVars(t *testing.T) {
	h, orch := setupTestRouter(t)
	seedService(t, orch, "svc")
	const path = "/api/v1/projects/proj-svc/env"
	if code, body := request(h, http.MethodPost, path, `[{"key":"A","value":"1"}]`); code != http.StatusOK {
		t.Fatalf("save = %d %s", code, body)
	}
	if code, body := request(h, http.MethodPost, path, `[{"key":"B","value":"1"},{"key":"B","value":"2"}]`); code != http.StatusBadRequest {
		t.Errorf("duplicate = %d %s, want 400", code, body)
	}
	if code, body := request(h, http.MethodGet, path, ""); code != http.StatusOK || !strings.Contains(body, `"key":"A"`) || strings.Contains(body, `"key":"B"`) {
		t.Errorf("after a refused save = %d %s", code, body)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		target := "/api/v1/projects/gone/env"
		if method == http.MethodDelete {
			target += "/A"
		}
		if code, body := request(h, method, target, ""); code != http.StatusNotFound {
			t.Errorf("%s for an unknown project = %d %s, want 404", method, code, body)
		}
	}
}

// The spec and the server must name the secret flag the same way, or clients store secrets in plain text.
func TestEnvVarSpecMatchesServer(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"EnvVarInput"} {
		props := spec.Components.Schemas[name].Properties
		if _, ok := props["isSecret"]; !ok || len(props) != 3 {
			t.Errorf("%s has properties %v, want key, value and isSecret", name, props)
		}
	}
}
