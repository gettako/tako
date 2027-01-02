package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// ServiceFugu is how Fugu treats a service, and how it does on the service's node.
type ServiceFugu struct {
	orchestrator.FuguSettings
	Node orchestrator.FuguNode     `json:"node"`
	Bans []orchestrator.FuguBanned `json:"bans"`
	// Checks are of the last hour, and missing without any.
	Checks *orchestrator.FuguChecks `json:"checks,omitempty"`
}

func fuguNode(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator) (db.Node, bool) {
	node, err := orch.Queries().GetNodeByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		RespondError(w, http.StatusNotFound, "node not found")
		return node, false
	}
	return node, true
}

func respondFuguNode(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, code int, nodeID string) {
	state, err := orch.FuguNode(r.Context(), nodeID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	RespondJSON(w, code, state)
}

func handleGetNodeFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if node, ok := fuguNode(w, r, orch); ok {
			orch.CheckFuguUpdate(r.Context(), node.ID)
			respondFuguNode(w, r, orch, http.StatusOK, node.ID)
		}
	}
}

func handleGetNodeFuguUsage(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if node, ok := fuguNode(w, r, orch); ok {
			RespondJSON(w, http.StatusOK, orch.FuguUsageHistory(node.ID))
		}
	}
}

func handleInstallNodeFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, ok := fuguNode(w, r, orch)
		if !ok {
			return
		}
		if node.IngressStatus == "disabled" {
			RespondError(w, http.StatusBadRequest, "this node has no Traefik, so no requests that Fugu could check")
			return
		}
		if orch.GetAgentSession(node.ID) == nil {
			RespondError(w, http.StatusConflict, "this node is offline")
			return
		}
		if err := orch.InstallFugu(r.Context(), node.ID); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		auditFugu(r, orch, "install_fugu", "node", node.ID, node.Name, nil)
		respondFuguNode(w, r, orch, http.StatusAccepted, node.ID)
	}
}

func handleUpdateNodeFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, ok := fuguNode(w, r, orch)
		if !ok {
			return
		}
		if err := orch.UpdateFugu(r.Context(), node.ID); err != nil {
			respondAddonError(w, err)
			return
		}
		auditFugu(r, orch, "upgrade_fugu", "node", node.ID, node.Name, nil)
		respondFuguNode(w, r, orch, http.StatusAccepted, node.ID)
	}
}

func respondAddonError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, orchestrator.ErrNoFugu), errors.Is(err, orchestrator.ErrNoTakoPro):
		code = http.StatusNotFound
	case errors.Is(err, orchestrator.ErrAddonPinned), errors.Is(err, orchestrator.ErrAddonOffline):
		code = http.StatusConflict
	}
	RespondError(w, code, err.Error())
}

func handleRemoveNodeFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, ok := fuguNode(w, r, orch)
		if !ok {
			return
		}
		// It goes on when the browser is closed. Stopped halfway, Fugu would be brought back.
		r = r.WithContext(context.WithoutCancel(r.Context()))
		purge := r.URL.Query().Get("purge") == "true"
		if err := orch.RemoveFugu(r.Context(), node.ID, purge); err != nil {
			RespondError(w, http.StatusBadGateway, "Fugu was not removed: "+err.Error())
			return
		}
		auditFugu(r, orch, "remove_fugu", "node", node.ID, node.Name, map[string]any{"purge": purge})
		respondFuguNode(w, r, orch, http.StatusOK, node.ID)
	}
}

func auditFugu(r *http.Request, orch *orchestrator.Orchestrator, action, kind, id, name string, meta map[string]any) {
	_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{Action: action, TargetType: kind, TargetID: id, TargetName: name, Metadata: meta})
}

func fuguService(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator) (db.Service, bool) {
	srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		RespondError(w, http.StatusNotFound, "service not found")
		return srv, false
	}
	return srv, true
}

func respondServiceFugu(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, srv db.Service) {
	settings, _, err := orch.FuguSettings(r.Context(), srv.ID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	node, err := orch.FuguNode(r.Context(), srv.NodeID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	bans, err := orch.ServiceFuguBans(r.Context(), srv.NodeID, srv.ID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	RespondJSON(w, http.StatusOK, ServiceFugu{FuguSettings: settings, Node: node, Bans: bans, Checks: orch.FuguCheckTimes(srv.NodeID, srv.Slug)})
}

func handleGetServiceFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if srv, ok := fuguService(w, r, orch); ok {
			respondServiceFugu(w, r, orch, srv)
		}
	}
}

func handleSetServiceFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		if srv.Type == "database" {
			RespondError(w, http.StatusBadRequest, "a database has no web requests that Fugu could check")
			return
		}
		var s orchestrator.FuguSettings
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if err := s.Check(); err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if name, ingress := nodeIngress(r.Context(), orch, srv.NodeID); ingress == "disabled" && s.Mode != "off" {
			now, _, err := orch.FuguSettings(r.Context(), srv.ID)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if now.Mode == "off" {
				RespondError(w, http.StatusBadRequest, fmt.Sprintf("node %s has no Traefik, so no requests that Fugu could check", name))
				return
			}
		}
		if err := orch.SetFuguSettings(r.Context(), srv.ID, s); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		auditFugu(r, orch, "update_service_fugu", "service", srv.ID, srv.Name, map[string]any{"mode": s.Mode, "profile": s.Profile, "failClosed": s.FailClosed})
		orch.RequestFuguChange(srv.NodeID)
		respondServiceFugu(w, r, orch, srv)
	}
}

func handleTestServiceFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		out, err := orch.TestFugu(r.Context(), srv)
		if why := orchestrator.ErrFuguTest(""); errors.As(err, &why) {
			RespondError(w, http.StatusConflict, why.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		auditFugu(r, orch, "test_service_fugu", "service", srv.ID, srv.Name, map[string]any{"domain": out.Domain})
		if ip := serviceNodeIP(r.Context(), orch, srv.NodeID); ip != "" && !orchestrator.IsWildcardDNSHost(out.Domain) {
			// A failed lookup says nothing about the domain.
			if _, problem, ok := lookupProblem(r.Context(), out.Domain, ip); ok {
				out.DomainProblem = problem
			}
		}
		RespondJSON(w, http.StatusOK, out)
	}
}

func respondFuguImpact(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, serviceID string) {
	impact, err := orch.FuguImpact(r.Context(), serviceID)
	if err != nil {
		respondFuguImpactError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, impact)
}

func respondFuguImpactError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	if why := orchestrator.ErrFuguImpact(""); errors.As(err, &why) {
		code = http.StatusConflict
	}
	RespondError(w, code, err.Error())
}

func handleGetFuguImpact(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if srv, ok := fuguService(w, r, orch); ok {
			respondFuguImpact(w, r, orch, srv.ID)
		}
	}
}

func handleFuguStrictTrial(orch *orchestrator.Orchestrator, start bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		action, err := "stop_fugu_strict_trial", error(nil)
		if start {
			action, err = "start_fugu_strict_trial", orch.TryFuguStrict(r.Context(), srv.ID, srv.NodeID)
		} else {
			err = orch.StopFuguStrictTrial(r.Context(), srv.ID)
		}
		if err != nil {
			respondFuguImpactError(w, err)
			return
		}
		auditFugu(r, orch, action, "service", srv.ID, srv.Name, nil)
		orch.RequestFuguChange(srv.NodeID)
		respondFuguImpact(w, r, orch, srv.ID)
	}
}

// handleBanFuguAddress takes the address in the body, so that no access log keeps it. The audit log
// names the ban instead, as in handleForgetFuguAddress.
func handleBanFuguAddress(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		var in struct {
			Address string `json:"address"`
			Minutes int    `json:"minutes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		address, err := netip.ParseAddr(strings.TrimSpace(in.Address))
		if err != nil || address.Zone() != "" {
			RespondError(w, http.StatusBadRequest, "address must be one IP address")
			return
		}
		// More would overflow a duration.
		minutes := min(max(in.Minutes, 0), int(orchestrator.FuguMaxBan/time.Minute)+1)
		id, err := orch.BanFuguAddress(r.Context(), srv.NodeID, srv.ID, address, time.Duration(minutes)*time.Minute)
		if why := orchestrator.ErrFuguBan(""); errors.As(err, &why) {
			RespondError(w, http.StatusBadRequest, why.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		auditFugu(r, orch, "ban_fugu_address", "service", srv.ID, srv.Name, map[string]any{"ban": id, "minutes": minutes})
		orch.RequestFuguChange(srv.NodeID)
		respondServiceFugu(w, r, orch, srv)
	}
}

func handleLiftFuguBan(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		id := chi.URLParam(r, "ban")
		found, err := orch.LiftFuguBan(r.Context(), srv.ID, id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !found {
			RespondError(w, http.StatusNotFound, "this ban is over already")
			return
		}
		auditFugu(r, orch, "lift_fugu_ban", "service", srv.ID, srv.Name, map[string]any{"ban": id})
		respondFuguChange(w, r, orch, func(w http.ResponseWriter, r *http.Request) { respondServiceFugu(w, r, orch, srv) })
	}
}

func handleListFuguServices(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := orch.FuguServiceModes(r.Context())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, list)
	}
}

func handleListFuguRules(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := orch.FuguRules(r.Context())
		if err == nil {
			err = orch.DescribeFuguRules(r.Context(), list)
		}
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, list)
	}
}

// handleSaveFuguRule adds a rule, or changes the one in the path. The audit log names it by its id,
// because the rest can hold the address of a visitor.
func handleSaveFuguRule(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name      string                         `json:"name"`
			Action    string                         `json:"action"`
			Enabled   *bool                          `json:"enabled"`
			ServiceID string                         `json:"serviceId"`
			Any       [][]orchestrator.FuguCondition `json:"any"`
			Minutes   *int                           `json:"minutes"`
			Position  *int                           `json:"position"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		rule := orchestrator.FuguRule{ID: chi.URLParam(r, "rule"), Name: in.Name, Action: in.Action, Enabled: in.Enabled == nil || *in.Enabled, ServiceID: in.ServiceID, Any: in.Any}
		id, found, err := orch.SaveFuguRule(r.Context(), orchestrator.FuguRuleChange{FuguRule: rule, Minutes: in.Minutes, Position: in.Position}, extractRequestIP(r))
		if !savedInFugu(w, found, err) {
			return
		}
		action := "update_fugu_rule"
		if rule.ID == "" {
			action = "create_fugu_rule"
		}
		auditFugu(r, orch, action, "settings", "fugu", "Fugu", map[string]any{"rule": id, "action": rule.Action, "enabled": rule.Enabled})
		respondFuguChange(w, r, orch, handleListFuguRules(orch))
	}
}

func handleOrderFuguRules(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			From []string `json:"from"`
			To   []string `json:"to"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		err := orch.OrderFuguRules(r.Context(), in.From, in.To, extractRequestIP(r))
		if errors.Is(err, orchestrator.ErrFuguRulesChanged) {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		if !savedInFugu(w, true, err) {
			return
		}
		auditFugu(r, orch, "order_fugu_rules", "settings", "fugu", "Fugu", map[string]any{"rules": in.To})
		respondFuguChange(w, r, orch, handleListFuguRules(orch))
	}
}

func handleRemoveFuguRule(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "rule")
		if found, err := orch.RemoveFuguRule(r.Context(), id); savedInFugu(w, found, err) {
			auditFugu(r, orch, "delete_fugu_rule", "settings", "fugu", "Fugu", map[string]any{"rule": id})
			respondFuguChange(w, r, orch, handleListFuguRules(orch))
		}
	}
}

// savedInFugu answers when a change of the rules did not work.
func savedInFugu(w http.ResponseWriter, found bool, err error) bool {
	why := orchestrator.ErrFuguBan("")
	switch {
	case errors.As(err, &why):
		RespondError(w, http.StatusBadRequest, why.Error())
	case err != nil:
		RespondError(w, http.StatusInternalServerError, err.Error())
	case !found:
		RespondError(w, http.StatusNotFound, "this entry is gone already")
	default:
		return true
	}
	return false
}

// respondFuguChange answers a change, which the nodes get in the background.
func respondFuguChange(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, list http.HandlerFunc) {
	if err := orch.SyncAllFugu(r.Context()); err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list(w, r)
}

func handleListServiceFuguEvents(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if srv, ok := fuguService(w, r, orch); ok {
			respondFuguEvents(w, r, orch, srv.ID)
		}
	}
}

func handleListFuguEvents(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		respondFuguEvents(w, r, orch, r.URL.Query().Get("service"))
	}
}

func respondFuguEvents(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, serviceID string) {
	q := r.URL.Query()
	f := orchestrator.FuguFilter{ServiceID: serviceID, Result: q.Get("result"), Search: q.Get("search"), Country: q.Get("country"), ID: q.Get("id"), GroupID: q.Get("group"), Grouped: q.Get("grouped") == "true"}
	if text := q.Get("before"); text != "" {
		var err error
		if f.Before, err = strconv.ParseInt(text, 10, 64); err != nil || f.Before < 1 {
			RespondError(w, http.StatusBadRequest, "before must be the seq of an event")
			return
		}
	}
	if err := f.Check(); err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	list, err := orch.FuguEvents(r.Context(), f, 50)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	countries, networks := countryDB.Load(), networkDB.Load()
	for i := range list {
		list[i].Country = countries.Country(list[i].ClientIP)
		list[i].ASN, list[i].ASOwner = networks.Network(list[i].ClientIP)
	}
	RespondJSON(w, http.StatusOK, list)
}

// fuguPeriod reads the filter and the start of a count. The current hour is the last one of it.
func fuguPeriod(r *http.Request) (f orchestrator.FuguFilter, since time.Time, err error) {
	q := r.URL.Query()
	days := 1
	if text := q.Get("days"); text != "" {
		if days, err = strconv.Atoi(text); err != nil || days < 1 || days > 14 {
			return f, since, errors.New("days must be from 1 to 14")
		}
	}
	f = orchestrator.FuguFilter{ServiceID: q.Get("service"), Result: q.Get("result"), Search: q.Get("search"), Country: q.Get("country")}
	return f, time.Now().UTC().Truncate(time.Hour).Add(-time.Duration(days*24-1) * time.Hour), f.Check()
}

func handleListFuguHours(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, since, err := fuguPeriod(r)
		if err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		list, err := orch.FuguHours(r.Context(), f, since)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, list)
	}
}

func handleListFuguCountries(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, since, err := fuguPeriod(r)
		if err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		list, err := orch.FuguCountries(r.Context(), f, since, 5)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, list)
	}
}

func handleListFuguSources(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		from, err := time.Parse(time.RFC3339, q.Get("from"))
		until, untilErr := time.Parse(time.RFC3339, q.Get("until"))
		if err != nil || untilErr != nil {
			RespondError(w, http.StatusBadRequest, "from and until must look like 2027-01-04T00:00:00Z")
			return
		}
		out, err := orch.FuguSources(r.Context(), q.Get("project"), from, until, 5)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		countries, networks := countryDB.Load(), networkDB.Load()
		for i := range out.Addresses {
			a := &out.Addresses[i]
			a.Country = countries.Country(a.Address)
			_, a.ASOwner = networks.Network(a.Address)
		}
		RespondJSON(w, http.StatusOK, out)
	}
}

// FuguOverview says whether there is anything of Fugu to show, and for how long its events are kept.
type FuguOverview struct {
	InUse     bool `json:"inUse"`
	EventDays int  `json:"eventDays"`
	// CTIKey says whether there is a key to ask CrowdSec about an address.
	CTIKey bool `json:"ctiKey"`
}

func handleGetFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		used, err := orch.FuguInUse(r.Context())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		days, err := orch.FuguEventDays(r.Context())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, FuguOverview{InUse: used, EventDays: days, CTIKey: ctiKey(r.Context(), orch) != ""})
	}
}

func handleSetFugu(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			EventDays int `json:"eventDays"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if in.EventDays < 1 || in.EventDays > orchestrator.FuguMaxEventDays {
			RespondError(w, http.StatusBadRequest, fmt.Sprintf("eventDays must be from 1 to %d", orchestrator.FuguMaxEventDays))
			return
		}
		if err := orch.SetFuguEventDays(r.Context(), in.EventDays); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		auditFugu(r, orch, "update_fugu_event_days", "settings", "fugu", "Fugu", map[string]any{"days": in.EventDays})
		handleGetFugu(orch)(w, r)
	}
}

// handleForgetFuguAddress takes the address in the body, so that no access log keeps it. The audit
// log does not name it either, or it would hold what was to be deleted.
func handleForgetFuguAddress(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		address, ok := bodyAddress(w, r)
		if !ok {
			return
		}
		forgetReputation(address)
		// It goes on when the browser is closed.
		r = r.WithContext(context.WithoutCancel(r.Context()))
		done, err := orch.ForgetFuguAddress(r.Context(), address)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		auditFugu(r, orch, "delete_fugu_address", "settings", "fugu", "Fugu", map[string]any{"events": done.Events, "failedNodes": len(done.Failed)})
		RespondJSON(w, http.StatusOK, done)
	}
}
