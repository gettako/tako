package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestServicePinAndNotes(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "ops-node", Name: "ops-node"}); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, name := range []string{"alpha", "bravo", "charlie"} {
		srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
			ProjectID: "proj-finance", NodeID: "ops-node", Name: name, Slug: name, Image: "nginx:alpine",
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, srv.ID)
	}

	patch := func(id, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+id+"/ops", bytes.NewReader([]byte(body))))
		return rec
	}
	list := func() []api.ServiceResponse {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/services", nil))
		var out []api.ServiceResponse
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	for _, s := range list() {
		if s.Pinned || s.Notes != "" {
			t.Fatalf("a new service must be unpinned with no note: %+v", s.Name)
		}
	}

	if rec := patch(ids[2], `{"pinned":true,"notes":"  binds legacy data, check env before redeploying  "}`); rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body.String())
	}
	got := list()
	if got[0].ID != ids[2] || !got[0].Pinned || got[0].Notes != "binds legacy data, check env before redeploying" {
		t.Fatalf("pinned service must come first with its trimmed note: %+v", got[0])
	}

	// Sending only the note leaves the pin alone, and the other way round.
	patch(ids[2], `{"notes":""}`)
	if g := list()[0]; g.ID != ids[2] || !g.Pinned || g.Notes != "" {
		t.Fatalf("clearing the note must keep the pin: %+v", g)
	}
	patch(ids[2], `{"pinned":false}`)
	for _, s := range list() {
		if s.Pinned {
			t.Fatalf("unpin failed for %s", s.Name)
		}
	}

	if rec := patch(ids[0], `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty body: %d", rec.Code)
	}
	if rec := patch(ids[0], `{"notes":"`+strings.Repeat("x", 4001)+`"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized note: %d", rec.Code)
	}
	if rec := patch("no-such-service", `{"pinned":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown service: %d", rec.Code)
	}
}
