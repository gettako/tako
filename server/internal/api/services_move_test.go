package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

func TestMoveService(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()
	q := orch.Queries()

	for _, p := range []string{"proj-a", "proj-b"} {
		if _, err := q.CreateProject(ctx, db.CreateProjectParams{ID: p, Name: p, Slug: p, Environment: "production", Status: "active", Tags: "[]"}); err != nil {
			t.Fatal(err)
		}
	}
	setEnv := func(project, key, val string) {
		enc, _ := security.Encrypt(val)
		if _, err := q.CreateProjectEnvVar(ctx, db.CreateProjectEnvVarParams{ID: project + key, ProjectID: project, Key: key, Value: enc}); err != nil {
			t.Fatal(err)
		}
	}
	setEnv("proj-a", "ONLY_A", "1")
	setEnv("proj-a", "BOTH_SAME", "x")
	setEnv("proj-a", "BOTH_DIFF", "old")
	setEnv("proj-a", "OWN", "shared")
	setEnv("proj-b", "ONLY_B", "2")
	setEnv("proj-b", "BOTH_SAME", "x")
	setEnv("proj-b", "BOTH_DIFF", "new")
	setEnv("proj-b", "OWN", "other")

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "proj-a", Name: "Web", Slug: "web"})
	if err != nil {
		t.Fatal(err)
	}
	ownEnc, _ := security.Encrypt("mine")
	if _, err := q.CreateServiceEnvVar(ctx, db.CreateServiceEnvVarParams{ID: "own", ServiceID: srv.ID, Key: "OWN", Value: ownEnc}); err != nil {
		t.Fatal(err)
	}
	// One node cannot run two services of the same name (#250), so this one has its own.
	if _, err := q.CreateNode(ctx, db.CreateNodeParams{ID: "node-2", Name: "node-2", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "proj-b", NodeID: "node-2", Name: "Web", Slug: "web"}); err != nil {
		t.Fatal(err)
	}
	other, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "proj-a", Name: "Api", Slug: "api"})
	if err != nil {
		t.Fatal(err)
	}

	call := func(method, path string, body any) *httptest.ResponseRecorder {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewReader(b)))
		return rec
	}

	t.Run("rejects bad targets", func(t *testing.T) {
		cases := []struct {
			name string
			id   string
			to   string
			code int
		}{
			{"missing", other.ID, "", http.StatusBadRequest},
			{"same project", other.ID, "proj-a", http.StatusBadRequest},
			{"unknown project", other.ID, "nope", http.StatusNotFound},
			{"unknown service", "nope", "proj-b", http.StatusNotFound},
			{"slug taken in target", srv.ID, "proj-b", http.StatusConflict},
		}
		for _, c := range cases {
			if rec := call(http.MethodPost, "/api/v1/services/"+c.id+"/move", map[string]string{"projectId": c.to}); rec.Code != c.code {
				t.Errorf("%s: want %d, got %d %s", c.name, c.code, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("preview lists keys and no values", func(t *testing.T) {
		// "web" collides in proj-b, so preview with another service moved to proj-b.
		rec := call(http.MethodGet, "/api/v1/services/"+other.ID+"/move-preview?projectId=proj-b", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		var p struct{ Gained, Lost, Changed []string }
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if !reflect.DeepEqual(p.Gained, []string{"ONLY_B"}) || !reflect.DeepEqual(p.Lost, []string{"ONLY_A"}) {
			t.Errorf("gained/lost: %+v", p)
		}
		if !reflect.DeepEqual(p.Changed, []string{"BOTH_DIFF", "OWN"}) {
			t.Errorf("changed: %+v", p)
		}
		if bytes.Contains(rec.Body.Bytes(), []byte("shared")) || bytes.Contains(rec.Body.Bytes(), []byte("new")) {
			t.Error("preview leaked a value")
		}
	})

	t.Run("move changes only the project and is audited", func(t *testing.T) {
		before, _ := q.GetServiceByID(ctx, other.ID)
		rec := call(http.MethodPost, "/api/v1/services/"+other.ID+"/move", map[string]string{"projectId": "proj-b"})
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		after, _ := q.GetServiceByID(ctx, other.ID)
		if after.ProjectID != "proj-b" {
			t.Fatalf("project not moved: %s", after.ProjectID)
		}
		after.ProjectID, after.UpdatedAt = before.ProjectID, before.UpdatedAt
		if !reflect.DeepEqual(before, after) {
			t.Errorf("move changed more than the project:\n%+v\n%+v", before, after)
		}
		inB, _ := q.ListServicesByProject(ctx, "proj-b")
		inA, _ := q.ListServicesByProject(ctx, "proj-a")
		if len(inB) != 2 || len(inA) != 1 {
			t.Errorf("lists after move: a=%d b=%d", len(inA), len(inB))
		}
		logs, _ := q.ListAuditLogs(ctx, db.ListAuditLogsParams{Limit: 50})
		found := false
		for _, l := range logs {
			found = found || (l.Action == "move_service" && l.TargetID == other.ID)
		}
		if !found {
			t.Error("no move_service audit entry")
		}
	})
}
