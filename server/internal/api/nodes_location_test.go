package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestNodeLocation_SetClearAndValidate(t *testing.T) {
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

	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-loc", Name: "node-loc", IpAddress: "203.0.113.9"}); err != nil {
		t.Fatal(err)
	}

	do := func(method, path string, body any) (*httptest.ResponseRecorder, NodeResponse) {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, rdr))
		var n NodeResponse
		_ = json.NewDecoder(rec.Body).Decode(&n)
		return rec, n
	}

	// A node starts unplaced: nothing is guessed from its address.
	if _, n := do(http.MethodGet, "/api/v1/nodes/node-loc", nil); n.Location != nil {
		t.Fatalf("a new node must have no location, got %+v", n.Location)
	}

	// Kalimantan, not the centroid of the country.
	rec, n := do(http.MethodPut, "/api/v1/nodes/node-loc/location", map[string]any{"latitude": -2.2136, "longitude": 113.9213, "city": "  Palangka Raya "})
	if rec.Code != http.StatusOK {
		t.Fatalf("set location: %d %s", rec.Code, rec.Body.String())
	}
	if n.Location == nil || n.Location.Latitude != -2.2136 || n.Location.Longitude != 113.9213 || n.Location.City != "Palangka Raya" {
		t.Fatalf("location not stored exactly: %+v", n.Location)
	}
	if _, n := do(http.MethodGet, "/api/v1/nodes/node-loc", nil); n.Location == nil || n.Location.Latitude != -2.2136 {
		t.Fatalf("location must survive a reload: %+v", n.Location)
	}

	// The equator and the prime meridian are valid places, not "unset".
	if rec, n := do(http.MethodPut, "/api/v1/nodes/node-loc/location", map[string]any{"latitude": 0, "longitude": 0}); rec.Code != http.StatusOK || n.Location == nil {
		t.Fatalf("0,0 must be accepted: %d %+v", rec.Code, n.Location)
	}

	for name, body := range map[string]map[string]any{
		"missing longitude": {"latitude": 10},
		"latitude too big":  {"latitude": 91, "longitude": 0},
		"longitude too big": {"latitude": 0, "longitude": -181},
		"city too long":     {"latitude": 0, "longitude": 0, "city": string(bytes.Repeat([]byte("a"), 81))},
	} {
		if rec, _ := do(http.MethodPut, "/api/v1/nodes/node-loc/location", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d", name, rec.Code)
		}
	}
	if rec, _ := do(http.MethodPut, "/api/v1/nodes/missing/location", map[string]any{"latitude": 1, "longitude": 1}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown node: want 404, got %d", rec.Code)
	}

	// A label alone changes the name on the map and keeps the position.
	do(http.MethodPut, "/api/v1/nodes/node-loc/location", map[string]any{"latitude": -2.2136, "longitude": 113.9213, "city": "Old"})
	rec, n = do(http.MethodPut, "/api/v1/nodes/node-loc/location", map[string]any{"city": " Edge Kalimantan "})
	if rec.Code != http.StatusOK || n.Label != "Edge Kalimantan" || n.Location == nil || n.Location.Latitude != -2.2136 {
		t.Fatalf("label only: %d label=%q loc=%+v", rec.Code, n.Label, n.Location)
	}

	// Clearing resets the node to automatic: no position, no label.
	rec, n = do(http.MethodDelete, "/api/v1/nodes/node-loc/location", nil)
	if rec.Code != http.StatusOK || n.Location != nil || n.Label != "" || n.LocationSource != "auto" {
		t.Fatalf("clear: %d label=%q %+v", rec.Code, n.Label, n.Location)
	}

	// A label can also be set on a node that has no position.
	rec, n = do(http.MethodPut, "/api/v1/nodes/node-loc/location", map[string]any{"city": "Rack 3"})
	if rec.Code != http.StatusOK || n.Label != "Rack 3" || n.Location != nil {
		t.Fatalf("label on unplaced node: %d label=%q %+v", rec.Code, n.Label, n.Location)
	}
}
