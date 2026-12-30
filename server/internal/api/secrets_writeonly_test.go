package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestSecretsAreWriteOnly(t *testing.T) {
	dbConn, err := store.OpenDB(filepath.Join(t.TempDir(), "secrets.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-sec", Name: "node-sec", IpAddress: "10.0.0.61"})
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-sec", NodeID: "node-sec", Name: "Sec", Slug: "sec-app", Type: "app", Image: "nginx:alpine",
	})
	if err != nil {
		t.Fatalf("CreateService: %v", err)
	}

	do := func(method, path string, payload any) *httptest.ResponseRecorder {
		var body []byte
		if payload != nil {
			body, _ = json.Marshal(payload)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	const plain = "hunter2-very-secret"

	rec := do(http.MethodPut, "/api/v1/services/"+srv.ID+"/env", []map[string]any{
		{"key": "TOKEN", "value": plain, "isSecret": true},
		{"key": "MODE", "value": "prod", "isSecret": false},
	})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), plain) {
		t.Fatalf("PUT must not echo the secret: %d %s", rec.Code, rec.Body.String())
	}

	for _, path := range []string{
		"/api/v1/services/" + srv.ID + "/env?reveal=true",
		"/api/v1/services/" + srv.ID,
		"/api/v1/services",
	} {
		rec := do(http.MethodGet, path, nil)
		if strings.Contains(rec.Body.String(), plain) || strings.Contains(rec.Body.String(), "enc:v1:") {
			t.Fatalf("GET %s leaked the secret: %s", path, rec.Body.String())
		}
	}

	// Saving the list with the mask keeps the stored value.
	rec = do(http.MethodPut, "/api/v1/services/"+srv.ID+"/env", []map[string]any{
		{"key": "TOKEN", "value": secretMask, "isSecret": true},
		{"key": "MODE", "value": "staging", "isSecret": false},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body.String())
	}
	stored, _ := orch.Queries().ListServiceEnvVars(ctx, srv.ID)
	for _, ev := range stored {
		if ev.Key == "TOKEN" {
			if got, _ := security.Decrypt(ev.Value); got != plain {
				t.Fatalf("masked save changed the stored secret, got %q", got)
			}
		}
	}

	// Sending a new value replaces it.
	do(http.MethodPut, "/api/v1/services/"+srv.ID+"/env", []map[string]any{
		{"key": "TOKEN", "value": "rotated", "isSecret": true},
	})
	stored, _ = orch.Queries().ListServiceEnvVars(ctx, srv.ID)
	if got, _ := security.Decrypt(stored[0].Value); got != "rotated" {
		t.Fatalf("rotation did not store the new value, got %q", got)
	}

	// Project shared env.
	proj, err := orch.Queries().GetProjectByID(ctx, "proj-sec")
	if err != nil {
		t.Skipf("project lookup: %v", err)
	}
	rec = do(http.MethodPost, "/api/v1/projects/"+proj.ID+"/env", []map[string]any{{"key": "SHARED", "value": plain, "isSecret": true}})
	if strings.Contains(rec.Body.String(), plain) {
		t.Fatalf("project POST leaked the secret: %s", rec.Body.String())
	}
	rec = do(http.MethodGet, "/api/v1/projects/"+proj.ID+"/env?reveal=true", nil)
	if strings.Contains(rec.Body.String(), plain) {
		t.Fatalf("project GET leaked the secret: %s", rec.Body.String())
	}
}
