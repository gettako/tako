package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
)

func TestEnrollTokenCarriesCAFingerprintAndBinding(t *testing.T) {
	database, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "")
	router := newTestRouter(t, database, orch)

	post := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
		return rec
	}

	rec := post("/api/v1/nodes/enroll-token")
	var res map[string]string
	_ = json.NewDecoder(rec.Body).Decode(&res)
	if rec.Code != 200 || res["token"] == "" || res["ca_fingerprint"] != orch.PKI().Fingerprint() {
		t.Fatalf("unexpected enroll-token response %d %v", rec.Code, res)
	}

	if rec := post("/api/v1/nodes/enroll-token?node_id=ghost"); rec.Code != http.StatusNotFound {
		t.Fatalf("binding to unknown node should 404, got %d", rec.Code)
	}

	before := orch.PKI().Fingerprint()
	if rec := post("/api/v1/nodes/server-cert/regenerate"); rec.Code != 200 {
		t.Fatalf("regenerate: %d", rec.Code)
	}
	if orch.PKI().Fingerprint() != before {
		t.Fatal("regenerating the server cert must not change the pinned CA")
	}
}
