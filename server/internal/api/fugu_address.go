package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
)

// ctiKeySetting holds the operator's own key of the CrowdSec CTI, encrypted like other secrets.
const ctiKeySetting = "crowdsec_cti_api_key"

// ctiURL is overridden in tests.
var ctiURL = "https://cti.api.crowdsec.net/v2/smoke/"

// FuguAddress is what the master knows about an address without asking anyone.
type FuguAddress struct {
	orchestrator.FuguAddressHistory
	// Public is false for an address that only means something in its own network.
	Public  bool   `json:"public"`
	Country string `json:"country,omitempty"`
	ASN     int    `json:"asn,omitempty"`
	ASOwner string `json:"asOwner,omitempty"`
}

// FuguReputation is what CrowdSec knows about an address.
type FuguReputation struct {
	// Reputation is malicious, suspicious, known, safe, benign or unknown.
	Reputation string `json:"reputation"`
	// Behaviors are the kinds of attack that others reported.
	Behaviors []string `json:"behaviors"`
	// Tags say what the address is, such as a VPN or the crawler of a search engine.
	Tags      []string `json:"tags"`
	FirstSeen string   `json:"firstSeen,omitempty"`
	LastSeen  string   `json:"lastSeen,omitempty"`
}

// bodyAddress takes the address from the body, so that no access log keeps it.
func bodyAddress(w http.ResponseWriter, r *http.Request) (netip.Addr, bool) {
	var in struct {
		Address string `json:"address"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return netip.Addr{}, false
	}
	address, err := netip.ParseAddr(strings.TrimSpace(in.Address))
	if err != nil || address.Zone() != "" {
		RespondError(w, http.StatusBadRequest, "address must be one IP address")
		return netip.Addr{}, false
	}
	return address.Unmap(), true
}

func handleGetFuguAddress(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		address, ok := bodyAddress(w, r)
		if !ok {
			return
		}
		ip := address.String()
		history, err := orch.FuguAddressHistory(r.Context(), ip)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out := FuguAddress{FuguAddressHistory: history, Public: isPublicIP(ip), Country: countryDB.Load().Country(ip)}
		out.ASN, out.ASOwner = networkDB.Load().Network(ip)
		RespondJSON(w, http.StatusOK, out)
	}
}

// ctiKey is the key to ask CrowdSec with, or "".
func ctiKey(ctx context.Context, orch *orchestrator.Orchestrator) string {
	setting, err := orch.Queries().GetSetting(ctx, ctiKeySetting)
	if err != nil {
		return ""
	}
	var stored string
	if json.Unmarshal([]byte(setting.Value), &stored) != nil || stored == "" {
		return ""
	}
	key, err := security.Decrypt(stored)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(key)
}

// reputations keeps the answers of CrowdSec for a day, in memory only: a key has few lookups.
var reputations = struct {
	sync.Mutex
	known map[netip.Addr]reputationAnswer
}{known: map[netip.Addr]reputationAnswer{}}

type reputationAnswer struct {
	FuguReputation
	at time.Time
}

const (
	reputationAge  = 24 * time.Hour
	maxReputations = 1000
)

func forgetReputation(address netip.Addr) {
	reputations.Lock()
	defer reputations.Unlock()
	delete(reputations.known, address)
}

func handleGetFuguReputation(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		address, ok := bodyAddress(w, r)
		if !ok {
			return
		}
		key := ctiKey(r.Context(), orch)
		if key == "" {
			RespondError(w, http.StatusConflict, "there is no CrowdSec CTI key")
			return
		}
		if !isPublicIP(address.String()) {
			RespondError(w, http.StatusBadRequest, "CrowdSec knows only public addresses")
			return
		}
		// Held during the lookup, so that two people who open the same address use one.
		reputations.Lock()
		defer reputations.Unlock()
		if answer, ok := reputations.known[address]; ok && time.Since(answer.at) < reputationAge {
			RespondJSON(w, http.StatusOK, answer.FuguReputation)
			return
		}
		reputation, err := askCTI(r.Context(), key, address)
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		if len(reputations.known) >= maxReputations {
			clear(reputations.known)
		}
		reputations.known[address] = reputationAnswer{reputation, time.Now()}
		RespondJSON(w, http.StatusOK, reputation)
	}
}

func askCTI(ctx context.Context, key string, address netip.Addr) (FuguReputation, error) {
	out := FuguReputation{Reputation: "unknown", Behaviors: []string{}, Tags: []string{}}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ctiURL+address.String(), nil)
	if err != nil {
		return out, errors.New("the CTI key cannot be used")
	}
	req.Header.Set("x-api-key", key)
	// A redirect would take the key along.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return out, errors.New("CrowdSec could not be reached")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return out, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return out, errors.New("CrowdSec refused the CTI key")
	case http.StatusTooManyRequests:
		return out, errors.New("the CTI key has no lookups left for now")
	default:
		return out, fmt.Errorf("CrowdSec answered with status %d", res.StatusCode)
	}
	type label struct {
		Label string `json:"label"`
	}
	var body struct {
		Reputation      string  `json:"reputation"`
		Behaviors       []label `json:"behaviors"`
		Classifications struct {
			Classifications []label `json:"classifications"`
			FalsePositives  []label `json:"false_positives"`
		} `json:"classifications"`
		History struct {
			FirstSeen string `json:"first_seen"`
			LastSeen  string `json:"last_seen"`
		} `json:"history"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 1<<20)).Decode(&body); err != nil {
		return out, errors.New("the answer of CrowdSec could not be read")
	}
	if body.Reputation != "" {
		out.Reputation = body.Reputation
	}
	for _, b := range body.Behaviors {
		out.Behaviors = append(out.Behaviors, b.Label)
	}
	for _, t := range append(body.Classifications.FalsePositives, body.Classifications.Classifications...) {
		out.Tags = append(out.Tags, t.Label)
	}
	out.FirstSeen, out.LastSeen = body.History.FirstSeen, body.History.LastSeen
	return out, nil
}
