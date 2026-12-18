package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// A service that was OOM-killed says so in its API response, in the list and on its own.
func TestServiceResponseShowsOOMKills(t *testing.T) {
	router, orch, database := setupSystemTestRouter(t)
	defer database.Close()
	ctx := context.Background()
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "w1", Name: "w1", IpAddress: "10.0.0.2", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "w1", Name: "web", Slug: "web", Type: "app", Image: "nginx", Ports: []int32{80}})
	if err != nil {
		t.Fatal(err)
	}
	get := func() map[string]any {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID, nil))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	if _, has := get()["oomKills"]; has {
		t.Fatal("no kills, no field")
	}
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "w1", ContainerEvents: []*takov1.ContainerEvent{{ContainerName: "tako-app-web", Kind: "oom", Timestamp: time.Now().Unix()}}}); err != nil {
		t.Fatal(err)
	}
	if got := get()["oomKills"]; got != float64(1) {
		t.Fatalf("oomKills = %v", got)
	}
	at, err := time.Parse(time.RFC3339, get()["lastOomAt"].(string))
	if err != nil || time.Since(at) > time.Minute || at.Year() < 2000 {
		t.Fatalf("lastOomAt must be the kill time, got %v (%v)", get()["lastOomAt"], err)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/services", nil))
	var list []map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	found := false
	for _, s := range list {
		if s["id"] == srv.ID && s["oomKills"] == float64(1) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the list must carry oomKills: %s", w.Body.String())
	}
}
