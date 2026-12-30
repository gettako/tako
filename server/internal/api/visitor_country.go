package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"

	"gettako.dev/tako/internal/geoip"
	"gettako.dev/tako/internal/orchestrator"
)

// liveMapSettingKey holds {"visitorCountry": bool}. Off unless an admin turns it on.
const liveMapSettingKey = "live_map_settings"

var countryDB atomic.Pointer[geoip.Reader]

// SetCountryDB installs the country database used for visitor countries.
// Pass nil when none is available.
func SetCountryDB(r *geoip.Reader) { countryDB.Store(r) }

var networkDB atomic.Pointer[geoip.Reader]

// SetNetworkDB installs the database used for the network of an attacker.
func SetNetworkDB(r *geoip.Reader) { networkDB.Store(r) }

func visitorCountryEnabled(ctx context.Context, orch *orchestrator.Orchestrator) bool {
	s, err := orch.Queries().GetSetting(ctx, liveMapSettingKey)
	if err != nil {
		return false
	}
	var v struct {
		VisitorCountry bool `json:"visitorCountry"`
	}
	if json.Unmarshal([]byte(s.Value), &v) != nil {
		return false
	}
	return v.VisitorCountry
}

// attachVisitorCountries resolves each entry's country on the server. Only the
// country code reaches the response; the address is looked up, not kept.
func attachVisitorCountries(ctx context.Context, orch *orchestrator.Orchestrator, entries []TraefikAccessLogEntry) {
	db := countryDB.Load()
	if db == nil || !visitorCountryEnabled(ctx, orch) {
		return
	}
	for i := range entries {
		var h struct {
			CF  string `json:"request_Cf-Connecting-Ip"`
			XFF string `json:"request_X-Forwarded-For"`
		}
		_ = json.Unmarshal([]byte(entries[i].RawJSON), &h)
		entries[i].Country = db.Country(geoip.ClientIP(h.CF, h.XFF, entries[i].ClientIP))
	}
}

// VisitorCountryStatus tells the console whether the feature can be offered.
type VisitorCountryStatus struct {
	Available   bool   `json:"available"`
	Enabled     bool   `json:"enabled"`
	Attribution string `json:"attribution,omitempty"`
}

func handleVisitorCountryStatus(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st := VisitorCountryStatus{Available: countryDB.Load() != nil}
		if st.Available {
			st.Enabled = visitorCountryEnabled(r.Context(), orch)
			st.Attribution = geoip.Attribution
		}
		RespondJSON(w, http.StatusOK, st)
	}
}
