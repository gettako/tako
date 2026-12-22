package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// Domains on a node without Traefik cannot be added, existing ones stay visible and removable,
// and a node that has not reported its ingress is not treated as having none.
func TestDomainsOnANodeWithoutIngress(t *testing.T) {
	router, orch, database := setupSystemTestRouter(t)
	defer database.Close()
	ctx := context.Background()

	node := func(id, ingress string) string {
		if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: id, Name: id, IpAddress: "10.0.1.1", Role: "worker"}); err != nil {
			t.Fatal(err)
		}
		if ingress != "" {
			if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id, IngressStatus: ingress}); err != nil {
				t.Fatal(err)
			}
		}
		srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "proj-x", NodeID: id, Name: id, Slug: id, Type: "app", Branch: "main", Ports: []int32{8080}})
		if err != nil {
			t.Fatal(err)
		}
		return srv.ID
	}
	call := func(method, path, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	off := node("node-off", "disabled")
	if code, body := call(http.MethodPost, "/api/v1/services/"+off+"/domains", `{"domain":"app.example.com"}`); code != http.StatusConflict || body["code"] != "no_ingress" {
		t.Fatalf("adding a domain without ingress: %d %v", code, body)
	}

	// A domain recorded before the node lost its ingress stays listed, marked, and can be removed.
	if _, err := orch.DB().ExecContext(ctx, `INSERT INTO service_domains (id, service_id, domain, ssl, is_primary, port, path, certificate_type, target_service) VALUES ('dom-old', ?, 'old.example.com', 1, 1, 80, '/', 'letsencrypt', '')`, off); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/services/"+off+"/domains", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var list []map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list) != 1 || list[0]["ingress"] != "disabled" {
		t.Fatalf("existing domain must be listed with the node's ingress: %s", w.Body.String())
	}
	// Replacing the set keeps what is there and refuses what is new.
	if code, _ := call(http.MethodPatch, "/api/v1/services/"+off, `{"domains":[{"domain":"old.example.com","port":80}]}`); code != http.StatusOK {
		t.Fatalf("keeping an existing domain: %d", code)
	}
	if code, body := call(http.MethodPatch, "/api/v1/services/"+off, `{"domains":[{"domain":"old.example.com","port":80},{"domain":"new.example.com","port":80}]}`); code != http.StatusConflict || body["code"] != "no_ingress" {
		t.Fatalf("adding through a service update: %d %v", code, body)
	}
	kept, err := orch.Queries().ListServiceDomains(ctx, off)
	if err != nil || len(kept) != 1 {
		t.Fatalf("domains after the updates: %+v %v", kept, err)
	}
	if code, _ := call(http.MethodDelete, "/api/v1/services/"+off+"/domains/"+kept[0].ID, ""); code != http.StatusOK && code != http.StatusNoContent {
		t.Fatalf("removing a domain: %d", code)
	}

	// Creating a service with domains on that node is refused too.
	code, body := call(http.MethodPost, "/api/v1/services", `{"projectId":"proj-x","nodeId":"node-off","name":"web","slug":"web","type":"app","image":"nginx","ports":[80],"domains":["web.example.com"]}`)
	if code != http.StatusConflict || body["code"] != "no_ingress" {
		t.Fatalf("creating a service with a domain: %d %v", code, body)
	}

	// Traefik down: allowed, with a warning. Active or not yet reported: allowed, no warning.
	for _, tc := range []struct {
		ingress string
		warn    bool
	}{{"degraded", true}, {"active", false}, {"", false}} {
		id := node("node-"+tc.ingress+"x", tc.ingress)
		code, body := call(http.MethodPost, "/api/v1/services/"+id+"/domains", `{"domain":"a-`+tc.ingress+`x.example.com"}`)
		if code != http.StatusCreated {
			t.Fatalf("%q: %d %v", tc.ingress, code, body)
		}
		if _, has := body["warning"]; has != tc.warn {
			t.Fatalf("%q: warning present = %v, want %v (%v)", tc.ingress, has, tc.warn, body)
		}
	}
}
