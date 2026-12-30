package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// An operator names a node without touching its hostname, and an empty name gives it back (#400).
func TestNodeRename(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "n1", Name: "n1", IpAddress: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "n1", Name: "sby.example.test", IpAddress: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}

	rename := func(name string) (int, NodeResponse) {
		b, _ := json.Marshal(map[string]string{"name": name})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/n1", bytes.NewReader(b)))
		var n NodeResponse
		_ = json.NewDecoder(rec.Body).Decode(&n)
		return rec.Code, n
	}

	code, n := rename("  UKPBJ - SBY ")
	if code != http.StatusOK || n.Name != "UKPBJ - SBY" || n.Hostname != "sby.example.test" || n.IPAddress != "10.0.0.1" {
		t.Fatalf("rename: %d %+v", code, n)
	}
	if code, _ := rename(strings.Repeat("a", 65)); code != http.StatusBadRequest {
		t.Fatalf("a long name: %d", code)
	}
	if code, n = rename(" "); code != http.StatusOK || n.Name != "sby.example.test" {
		t.Fatalf("reset: %d %q", code, n.Name)
	}
}
