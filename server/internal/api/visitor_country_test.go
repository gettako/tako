package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/geoip"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

// testCountryDB knows one network, with its owner.
func testCountryDB(t *testing.T) *geoip.Reader {
	t.Helper()
	w, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: "DBIP-Country-Lite", RecordSize: 24})
	if err != nil {
		t.Fatal(err)
	}
	_, n, _ := net.ParseCIDR("103.10.0.0/16")
	if err := w.Insert(n, mmdbtype.Map{
		"country":                        mmdbtype.Map{"iso_code": mmdbtype.String("ID")},
		"autonomous_system_number":       mmdbtype.Uint32(64500),
		"autonomous_system_organization": mmdbtype.String("Example Hosting"),
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "c.mmdb")
	f, _ := os.Create(path)
	if _, err := w.WriteTo(f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	r, err := geoip.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetCountryDB(nil); r.Close() })
	return r
}

func TestVisitorCountry(t *testing.T) {
	lines := `{"StartUTC":"2026-06-07T10:00:01Z","ClientHost":"103.10.4.9","RequestMethod":"GET","RequestPath":"/a","DownstreamStatus":200,"Duration":1000000,"RouterName":"r@file","ServiceName":"s"}` + "\n" +
		`{"StartUTC":"2026-06-07T10:00:02Z","ClientHost":"172.18.0.2","request_X-Forwarded-For":"103.10.7.7","RequestMethod":"GET","RequestPath":"/b","DownstreamStatus":200,"Duration":1000000,"RouterName":"r@file","ServiceName":"s"}` + "\n" +
		`{"StartUTC":"2026-06-07T10:00:03Z","ClientHost":"10.0.0.5","RequestMethod":"GET","RequestPath":"/c","DownstreamStatus":200,"Duration":1000000,"RouterName":"r@file","ServiceName":"s"}` + "\n"
	logPath := filepath.Join(t.TempDir(), "access.log")
	if err := os.WriteFile(logPath, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", logPath)

	database, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	router := newTestRouter(t, database, orch)
	if _, err := orch.Queries().CreateNode(context.Background(), db.CreateNodeParams{ID: "n1", Name: "n1", IpAddress: "192.168.1.100", Status: "online"}); err != nil {
		t.Fatal(err)
	}

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	countries := func() map[string]string {
		rec := get("/api/v1/ingress/access-logs")
		var rows []TraefikAccessLogEntry
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		out := map[string]string{}
		for _, r := range rows {
			out[r.Path] = r.Country
		}
		return out
	}
	setEnabled := func(on bool) {
		body, _ := json.Marshal(map[string]any{"value": map[string]bool{"visitorCountry": on}})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/settings/live_map_settings", bytes.NewReader(body)))
		if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
			t.Fatalf("setting: %d %s", rec.Code, rec.Body.String())
		}
	}

	// No database: the feature is unavailable and entries carry no country.
	var st VisitorCountryStatus
	_ = json.Unmarshal(get("/api/v1/ingress/visitor-country").Body.Bytes(), &st)
	if st.Available {
		t.Fatal("must be unavailable without a database")
	}

	SetCountryDB(testCountryDB(t))
	_ = json.Unmarshal(get("/api/v1/ingress/visitor-country").Body.Bytes(), &st)
	if !st.Available || st.Enabled || !strings.Contains(st.Attribution, "DB-IP") {
		t.Fatalf("with a database but not opted in: %+v", st)
	}

	// Opt-in is off by default, so no country is attached.
	for p, c := range countries() {
		if c != "" {
			t.Fatalf("%s got country %q before opt-in", p, c)
		}
	}

	setEnabled(true)
	got := countries()
	if got["/a"] != "ID" {
		t.Errorf("direct client: %q", got["/a"])
	}
	if got["/b"] != "ID" {
		t.Errorf("behind a proxy, from X-Forwarded-For: %q", got["/b"])
	}
	// #343: the logs of one node and of one service name the country too.
	if _, err := orch.DB().Exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p'); INSERT INTO services (id, project_id, node_id, name, slug) VALUES ('s', 'p', 'n1', 's', 's')`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/nodes/n1/traefik/access-logs", "/api/v1/services/s/access-logs"} {
		if body := get(path).Body.String(); !strings.Contains(body, `"country":"ID"`) {
			t.Errorf("%s has no country: %s", path, body)
		}
	}
	if got["/c"] != "" {
		t.Errorf("private address must have no country, got %q", got["/c"])
	}

	// The address is only used for the lookup: the country is all the map needs.
	rec := get("/api/v1/ingress/visitor-country")
	if strings.Contains(rec.Body.String(), "103.10") {
		t.Error("status leaked an address")
	}

	setEnabled(false)
	for p, c := range countries() {
		if c != "" {
			t.Fatalf("%s kept country %q after turning it off", p, c)
		}
	}
}
