package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

const (
	ruleDisk          = "node_disk"
	ruleMemory        = "node_memory"
	ruleNodeOffline   = "node_offline"
	ruleServiceDown   = "service_down"
	ruleServiceOOM    = "service_oom"
	ruleCronFailed    = "cron_failed"
	ruleFuguDown      = "fugu_down"
	ruleDomainDNS     = "domain_dns"
	ruleBackupFailed  = "backup_failed"
	ruleBackupOverdue = "backup_overdue"

	alertRulesKey = "alert_rules"
	alertCooldown = time.Hour
	// alertSamples is how many samples in a row it takes to fire, and to recover.
	alertSamples = 3
)

// AlertRule is one rule's configuration. Threshold and Minutes are 0 for rules without them.
type AlertRule struct {
	ID        string  `json:"id"`
	Enabled   bool    `json:"enabled"`
	Threshold float64 `json:"threshold,omitempty"` // percent
	Minutes   int     `json:"minutes,omitempty"`   // how long it has to last
}

var defaultAlertRules = []AlertRule{
	{ID: ruleDisk, Enabled: true, Threshold: 85, Minutes: 5},
	{ID: ruleMemory, Enabled: true, Threshold: 90, Minutes: 10},
	{ID: ruleNodeOffline, Enabled: true, Minutes: 5},
	{ID: ruleServiceDown, Enabled: true, Minutes: 5},
	{ID: ruleServiceOOM, Enabled: true},
	{ID: ruleCronFailed, Enabled: true},
	{ID: ruleFuguDown, Enabled: true, Minutes: 5},
	{ID: ruleDomainDNS, Enabled: true, Minutes: 15},
	{ID: ruleBackupFailed, Enabled: true},
	{ID: ruleBackupOverdue, Enabled: true},
}

// loadAlertRules returns every rule, with what was saved laid over the defaults.
func loadAlertRules(ctx context.Context, orch *orchestrator.Orchestrator) []AlertRule {
	saved := map[string]AlertRule{}
	if row, err := orch.Queries().GetSetting(ctx, alertRulesKey); err == nil {
		_ = json.Unmarshal([]byte(row.Value), &saved)
	}
	rules := make([]AlertRule, 0, len(defaultAlertRules))
	for _, rule := range defaultAlertRules {
		if s, ok := saved[rule.ID]; ok {
			s.ID = rule.ID
			rule = s
		}
		rules = append(rules, rule)
	}
	return rules
}

// alertSample is one reading of one target under one rule.
type alertSample struct {
	rule, target, name string
	bad                bool
	// fired and recovered are the message titles; detail goes into the body of the first.
	fired, recovered, detail string
	// stoppedAt is when the target was last taken out of the rule while it was bad.
	stoppedAt time.Time
}

// collectAlertSamples reads every rule's targets. A target whose value is unknown right now, such as
// the disk of an offline node, is listed in unknown so its state is left as it is.
func collectAlertSamples(ctx context.Context, orch *orchestrator.Orchestrator, rules map[string]AlertRule, now time.Time) (samples []alertSample, unknown map[[2]string]bool, err error) {
	unknown = map[[2]string]bool{}
	nodes, err := orch.Queries().ListNodes(ctx)
	if err != nil {
		return nil, nil, err
	}
	services, err := orch.Queries().ListAllServices(ctx)
	if err != nil {
		return nil, nil, err
	}
	perNode := map[string]int{}
	for _, s := range services {
		perNode[s.NodeID]++
	}

	offline, nodeName := map[string]bool{}, map[string]string{}
	for _, n := range nodes {
		nodeName[n.ID] = n.Name
		offline[n.ID] = n.Status == "offline"
		seen := "never"
		if n.LastHeartbeat.Valid {
			seen = n.LastHeartbeat.Time.UTC().Format("2006-01-02 15:04 UTC")
		}
		samples = append(samples, alertSample{
			rule: ruleNodeOffline, target: n.ID, name: n.Name, bad: offline[n.ID],
			fired:     fmt.Sprintf("Node %s is offline", n.Name),
			recovered: fmt.Sprintf("Node %s is back online", n.Name),
			detail:    fmt.Sprintf("Offline for more than %d minutes. Last heartbeat: %s. Services on it: %d.", rules[ruleNodeOffline].Minutes, seen, perNode[n.ID]),
		})
		for _, m := range []struct {
			rule, noun  string
			used, total float64
		}{
			{ruleDisk, "Disk", n.DiskUsedGb, n.DiskTotalGb},
			{ruleMemory, "Memory", float64(n.MemoryUsedMb), float64(n.MemoryTotalMb)},
		} {
			if offline[n.ID] || m.total <= 0 {
				unknown[[2]string{m.rule, n.ID}] = true
				continue
			}
			percent, limit := m.used/m.total*100, rules[m.rule].Threshold
			samples = append(samples, alertSample{
				rule: m.rule, target: n.ID, name: n.Name, bad: percent >= limit,
				fired:     fmt.Sprintf("%s on node %s is at %.0f%%", m.noun, n.Name, percent),
				recovered: fmt.Sprintf("%s on node %s is back to %.0f%%", m.noun, n.Name, percent),
				detail:    fmt.Sprintf("Above the threshold of %.0f%% for more than %d minutes.", limit, rules[m.rule].Minutes),
			})
		}
	}

	protected, err := orch.FuguProtected(ctx)
	if err != nil {
		return nil, nil, err
	}
	for id, names := range protected {
		state, err := orch.FuguNode(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if offline[id] || state.Pending {
			unknown[[2]string{ruleFuguDown, id}] = true
			continue
		}
		problem := state.Error
		if !state.Installed {
			problem = "Fugu is not installed there."
		}
		samples = append(samples, alertSample{
			rule: ruleFuguDown, target: id, name: nodeName[id], bad: problem != "",
			fired:     fmt.Sprintf("Fugu does not work on node %s", nodeName[id]),
			recovered: fmt.Sprintf("Fugu works again on node %s", nodeName[id]),
			detail:    fmt.Sprintf("%s Services without protection: %s.", strings.TrimSuffix(problem, ".")+".", strings.Join(names, ", ")),
		})
	}

	cronRuns, err := lastCronRuns(ctx, orch)
	if err != nil {
		return nil, nil, err
	}
	oomKills := orch.OOMSummaries(ctx)
	for _, s := range services {
		if offline[s.NodeID] {
			// The node's own alert covers its services.
			unknown[[2]string{ruleServiceDown, s.ID}] = true
			unknown[[2]string{ruleServiceOOM, s.ID}] = true
			for _, run := range cronRuns[s.ID] {
				unknown[[2]string{ruleCronFailed, run.target}] = true
			}
			continue
		}
		if s.Status == "stopped" || s.Status == "maintenance" || s.MaintenanceMode != 0 {
			continue // down on purpose
		}
		for _, run := range cronRuns[s.ID] {
			if run.outdated {
				unknown[[2]string{ruleCronFailed, run.target}] = true
				continue
			}
			samples = append(samples, alertSample{
				rule: ruleCronFailed, target: run.target, name: fmt.Sprintf("%s (%s)", run.job, s.Name), bad: run.failed,
				fired:     fmt.Sprintf("Cron job %s of service %s failed", run.job, s.Name),
				recovered: fmt.Sprintf("Cron job %s of service %s works again", run.job, s.Name),
				detail:    fmt.Sprintf("Exit code: %d. The output is in the past runs of the job.", run.exitCode),
			})
		}
		// Without a kill in the last hour there is no sample, so the alert ends without a message.
		if oom := oomKills[s.ID]; now.Sub(oom.Last) < alertCooldown {
			samples = append(samples, alertSample{
				rule: ruleServiceOOM, target: s.ID, name: s.Name, bad: true,
				fired:  fmt.Sprintf("Service %s ran out of memory", s.Name),
				detail: fmt.Sprintf("It was ended at its memory limit on node %s. Times in the last 24 hours: %d.", nodeName[s.NodeID], oom.Kills),
			})
		}
		problem := ""
		if s.Type == orchestrator.TypeExternal {
			now := orch.ExternalHealth(s.ID)
			if now.State == "" {
				unknown[[2]string{ruleServiceDown, s.ID}] = true
				continue
			}
			problem = now.Detail
		} else if pt, ok := orch.GetLatestServiceTelemetry(s.ID, s.Slug); !ok {
			problem = "it has no running container"
		} else if pt.State == "restarting" {
			problem = "its container keeps restarting"
		} else if pt.Health == "unhealthy" {
			problem = "it fails its health check"
		}
		// Without a live deployment nothing is expected to run, but only a running container ends an alert.
		if problem != "" && s.Status != "healthy" && s.Status != "unhealthy" && !orch.HasLiveDeployment(ctx, s.ID) {
			unknown[[2]string{ruleServiceDown, s.ID}] = true
			continue
		}
		samples = append(samples, alertSample{
			rule: ruleServiceDown, target: s.ID, name: s.Name, bad: problem != "",
			fired:     fmt.Sprintf("Service %s is down: %s", s.Name, problem),
			recovered: fmt.Sprintf("Service %s is running again", s.Name),
			detail:    fmt.Sprintf("Down for more than %d minutes on node %s.", rules[ruleServiceDown].Minutes, nodeName[s.NodeID]),
		})
	}

	domains, err := domainDNSSamples(ctx, orch)
	if err != nil {
		return nil, nil, err
	}
	samples = append(samples, domains...)

	volumes, err := volumeBackupHealth(ctx, orch, now)
	if err != nil {
		return nil, nil, err
	}
	backup := func(target, name, noun string, h BackupHealth) {
		last := "never"
		if h.LastSuccessAt != "" {
			last = h.LastSuccessAt
		}
		reason := "The last attempt failed."
		if h.State == backupCopyFailed {
			reason = "It was taken, but the upload to S3 failed."
		}
		failed := h.State == backupFailed || h.State == backupCopyFailed
		// Without a schedule nothing is late, and a failed backup is only over when one succeeds.
		if failed || h.Scheduled || !h.failing {
			samples = append(samples, alertSample{
				rule: ruleBackupFailed, target: target, name: name, bad: failed, stoppedAt: h.stoppedAt,
				fired: noun + " failed", recovered: noun + " works again",
				detail: fmt.Sprintf("%s Last success: %s.", reason, last),
			})
		}
		if h.Scheduled {
			samples = append(samples, alertSample{
				rule: ruleBackupOverdue, target: target, name: name, bad: h.overdue, stoppedAt: h.stoppedAt,
				fired: noun + " is overdue", recovered: noun + " is up to date again",
				detail: fmt.Sprintf("Its scheduled time has passed. Last success: %s.", last),
			})
		}
	}
	snapshot := snapshotHealth(ctx, orch, now)
	backup("snapshot", "Cluster snapshot", "The cluster snapshot", snapshot)
	for _, v := range volumes {
		backup(v.ServiceID, v.ServiceName, "The volume backup of service "+v.ServiceName, v.BackupHealth)
	}
	databases, err := databaseBackupHealth(ctx, orch, now)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range databases {
		backup(databaseAlertTarget(d.ServiceID), d.ServiceName, "The database backup of service "+d.ServiceName, d.BackupHealth)
	}
	return samples, unknown, nil
}

type alertState struct {
	name       string
	bad, good  int
	since      time.Time
	firing     bool
	firedAt    time.Time
	told       []string // channels that were told it fires and not yet that it is over
	notifiedAt time.Time
}

type alertMessage int

const (
	sendNothing alertMessage = iota
	sendFired
	sendRecovered
)

// advance feeds one sample into the state and says which message is due.
func (s *alertState) advance(rule AlertRule, bad bool, now time.Time) alertMessage {
	needed := alertSamples
	switch rule.ID {
	case ruleBackupFailed, ruleBackupOverdue, ruleCronFailed, ruleServiceOOM:
		needed = 1 // a record is a fact, not a reading that can spike
	}
	if bad {
		s.good = 0
		if s.bad++; s.bad == 1 {
			s.since = now
		}
		if !s.firing && s.bad >= needed && now.Sub(s.since) >= time.Duration(rule.Minutes)*time.Minute {
			s.firing, s.firedAt = true, now
		}
		// The cooldown is for a new firing, not for channels that still miss this one.
		if s.firing && (!s.notifiedAt.Before(s.firedAt) || now.Sub(s.notifiedAt) >= alertCooldown) {
			return sendFired
		}
		return sendNothing
	}
	s.bad = 0
	if s.good++; s.good >= needed {
		s.firing = false
	}
	if !s.firing && len(s.told) > 0 {
		return sendRecovered
	}
	return sendNothing
}

// deliver sends the message to the channels that still miss it. One that failed stays due, and the
// next evaluation tries it again.
func (s *alertState) deliver(ctx context.Context, orch *orchestrator.Orchestrator, sample alertSample, message alertMessage, now time.Time) error {
	told := func(channel string) bool { return slices.Contains(s.told, channel) }
	switch message {
	case sendFired:
		took, _, err := orch.SendAlert(ctx, now, sample.fired, sample.detail, func(channel string) bool { return !told(channel) })
		if err != nil {
			return err
		}
		if len(took) > 0 {
			s.told, s.notifiedAt = append(s.told, took...), now
		}
	case sendRecovered:
		_, missed, err := orch.SendAlert(ctx, now, sample.recovered, "", told)
		if err != nil {
			return err
		}
		s.told = missed
	}
	return nil
}

// StartAlertWatcher evaluates the alert rules once a minute.
func StartAlertWatcher(ctx context.Context, orch *orchestrator.Orchestrator, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		var known []FiringAlert
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				checkAlerts(ctx, orch, now.UTC())
				known = announceAlerts(ctx, orch, known)
			}
		}
	}()
}

// announceAlerts tells open consoles when other alerts fire than the known ones, and returns those.
func announceAlerts(ctx context.Context, orch *orchestrator.Orchestrator, known []FiringAlert) []FiringAlert {
	states, err := loadAlertStates(ctx, orch)
	if err != nil {
		log.Printf("[tako-alerts] %v", err)
		return known
	}
	firing, err := firingAlerts(ctx, orch, states)
	if err != nil {
		log.Printf("[tako-alerts] %v", err)
		return known
	}
	if !slices.Equal(firing, known) {
		orch.Bus().Publish(events.Event{Type: events.EventAlertsChanged, Payload: struct{}{}})
	}
	return firing
}

// checkAlerts sends the heartbeat only after the rules were evaluated, so it stops when alerts do.
func checkAlerts(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) {
	err := evaluateAlerts(ctx, orch, now)
	if err == nil {
		err = orch.SendHeartbeat(ctx, now)
	}
	if err != nil {
		log.Printf("[tako-alerts] %v", err)
	}
}

func evaluateAlerts(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) error {
	rules := map[string]AlertRule{}
	for _, r := range loadAlertRules(ctx, orch) {
		rules[r.ID] = r
	}
	samples, unknown, err := collectAlertSamples(ctx, orch, rules, now)
	if err != nil {
		return fmt.Errorf("read alert targets: %w", err)
	}
	states, err := loadAlertStates(ctx, orch)
	if err != nil {
		return fmt.Errorf("read alert states: %w", err)
	}

	for _, sample := range samples {
		key := [2]string{sample.rule, sample.target}
		if !rules[sample.rule].Enabled {
			continue
		}
		if s := states[key]; s.firing && !sample.bad && sample.stoppedAt.After(s.firedAt) {
			continue
		}
		state, before := states[key], states[key]
		delete(states, key)
		state.name = sample.name
		if err := state.deliver(ctx, orch, sample, state.advance(rules[sample.rule], sample.bad, now), now); err != nil {
			log.Printf("[tako-alerts] %s for %s: %v", sample.rule, sample.name, err)
		}
		if state.bad == 0 && before.bad == 0 && !state.firing && !before.firing && len(before.told) == 0 && before.name == state.name {
			continue // healthy before and now
		}
		if err := saveAlertState(ctx, orch, key, state); err != nil {
			return fmt.Errorf("save alert state: %w", err)
		}
	}

	// What is left was not sampled: the rule or the backup schedule is off, or the target is gone. None is a recovery.
	for key, state := range states {
		if (unknown[key] && rules[key[0]].Enabled) || (!state.firing && state.bad == 0 && len(state.told) == 0) {
			continue
		}
		state.bad, state.good, state.firing, state.told = 0, 0, false, nil
		if err := saveAlertState(ctx, orch, key, state); err != nil {
			return fmt.Errorf("save alert state: %w", err)
		}
	}
	return nil
}

// databaseAlertTarget keeps the alerts of the database backup apart from those of the volumes.
func databaseAlertTarget(serviceID string) string { return "database:" + serviceID }

// endAlertsOfDeletedPlan ends the backup alerts of a service without a recovery message, unless
// another plan of the service still gives a reason for them.
func endAlertsOfDeletedPlan(ctx context.Context, orch *orchestrator.Orchestrator, backups []ServiceBackupHealth, serviceID, target string) error {
	failed, overdue := false, false
	for _, b := range backups {
		if b.ServiceID == serviceID {
			failed, overdue = b.State == backupFailed || b.State == backupCopyFailed, b.overdue
		}
	}
	for rule, stays := range map[string]bool{ruleBackupFailed: failed, ruleBackupOverdue: overdue} {
		if stays {
			continue
		}
		if _, err := orch.DB().ExecContext(ctx, "UPDATE alert_states SET bad = 0, firing = 0, told = '' WHERE rule = ? AND target = ?", rule, target); err != nil {
			return err
		}
	}
	return nil
}

func loadAlertStates(ctx context.Context, orch *orchestrator.Orchestrator) (map[[2]string]alertState, error) {
	rows, err := orch.DB().QueryContext(ctx, `
		SELECT rule, target, target_name, bad, good, since, firing, fired_at, told, notified_at FROM alert_states`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[[2]string]alertState{}
	for rows.Next() {
		var key [2]string
		var s alertState
		var since, firedAt, told, notifiedAt string
		if err := rows.Scan(&key[0], &key[1], &s.name, &s.bad, &s.good, &since, &s.firing, &firedAt, &told, &notifiedAt); err != nil {
			return nil, err
		}
		s.since, _ = time.Parse(time.RFC3339, since)
		s.firedAt, _ = time.Parse(time.RFC3339, firedAt)
		s.notifiedAt, _ = time.Parse(time.RFC3339, notifiedAt)
		if told != "" {
			s.told = strings.Split(told, ",")
		}
		states[key] = s
	}
	return states, rows.Err()
}

func saveAlertState(ctx context.Context, orch *orchestrator.Orchestrator, key [2]string, s alertState) error {
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	// notified is only read by the version before told existed, after a rollback.
	_, err := orch.DB().ExecContext(ctx, `
		INSERT INTO alert_states (rule, target, target_name, bad, good, since, firing, fired_at, notified, told, notified_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(rule, target) DO UPDATE SET target_name = excluded.target_name, bad = excluded.bad,
			good = excluded.good, since = excluded.since, firing = excluded.firing, fired_at = excluded.fired_at,
			notified = excluded.notified, told = excluded.told, notified_at = excluded.notified_at`,
		key[0], key[1], s.name, s.bad, s.good, stamp(s.since), s.firing, stamp(s.firedAt), len(s.told) > 0, strings.Join(s.told, ","), stamp(s.notifiedAt))
	return err
}

// AlertRuleStatus is a rule with what it did last.
type AlertRuleStatus struct {
	AlertRule
	Firing      []string `json:"firing"` // names of the targets it fires for now
	LastFiredAt string   `json:"lastFiredAt,omitempty"`
	LastTarget  string   `json:"lastTarget,omitempty"`
}

// FiringAlert is something that is wrong now, and where to look at it.
type FiringAlert struct {
	// Rule is the ID of an alert rule, or "certificate".
	Rule  string `json:"rule"`
	Name  string `json:"name"`
	Since string `json:"since,omitempty"`
	// NodeID, or ServiceID with ProjectID, is what it is about. A cluster snapshot has neither.
	NodeID    string `json:"nodeId,omitempty"`
	ServiceID string `json:"serviceId,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	// Database tells the backup of a database from that of the volumes of the same service.
	Database bool `json:"database,omitempty"`
}

// ruleCertificate is no rule that can be changed: certificates have their own watcher.
const ruleCertificate = "certificate"

// firingAlerts lists what is wrong now, the newest first.
func firingAlerts(ctx context.Context, orch *orchestrator.Orchestrator, states map[[2]string]alertState) ([]FiringAlert, error) {
	services, err := orch.Queries().ListAllServices(ctx)
	if err != nil {
		return nil, err
	}
	project := map[string]string{}
	for _, s := range services {
		project[s.ID] = s.ProjectID
	}
	out := []FiringAlert{}
	for key, s := range states {
		if !s.firing {
			continue
		}
		alert := FiringAlert{Rule: key[0], Name: s.name, Since: s.since.Format(time.RFC3339)}
		switch key[0] {
		case ruleDisk, ruleMemory, ruleNodeOffline, ruleFuguDown:
			alert.NodeID = key[1]
		default:
			// The target of a domain or a cron job starts with its service, that of a database backup has a prefix.
			target, database := strings.CutPrefix(key[1], databaseAlertTarget(""))
			id, _, _ := strings.Cut(target, " ")
			alert.Database = database
			if project[id] != "" {
				alert.ServiceID, alert.ProjectID = id, project[id]
			}
		}
		out = append(out, alert)
	}
	for _, c := range orch.CertificatesInTrouble(ctx) {
		out = append(out, FiringAlert{Rule: ruleCertificate, Name: c.Domain, ServiceID: c.ServiceID, ProjectID: project[c.ServiceID]})
	}
	slices.SortFunc(out, func(a, b FiringAlert) int {
		return cmp.Or(strings.Compare(b.Since, a.Since), strings.Compare(a.Rule, b.Rule), strings.Compare(a.Name, b.Name))
	})
	return out, nil
}

func registerAlertRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	respond := func(w http.ResponseWriter, r *http.Request) {
		states, err := loadAlertStates(r.Context(), orch)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the alerts")
			return
		}
		failures, err := orch.NotificationFailures(r.Context())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the failed deliveries")
			return
		}
		rules := []AlertRuleStatus{}
		for _, rule := range loadAlertRules(r.Context(), orch) {
			status := AlertRuleStatus{AlertRule: rule, Firing: []string{}}
			var last time.Time
			for key, s := range states {
				if key[0] != rule.ID {
					continue
				}
				if s.firing {
					status.Firing = append(status.Firing, s.name)
				}
				if s.firedAt.After(last) {
					last, status.LastFiredAt, status.LastTarget = s.firedAt, s.firedAt.Format(time.RFC3339), s.name
				}
			}
			slices.Sort(status.Firing)
			rules = append(rules, status)
		}
		firing, err := firingAlerts(r.Context(), orch, states)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the alerts")
			return
		}
		RespondJSON(w, http.StatusOK, map[string]any{"firing": firing, "rules": rules, "deliveryFailures": failures})
	}

	r.Get("/alerts", respond)
	r.With(RequireAdmin).Put("/alerts/rules", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Rules []AlertRule `json:"rules"`
		}
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		saved := map[string]AlertRule{}
		for _, rule := range loadAlertRules(r.Context(), orch) {
			saved[rule.ID] = rule
		}
		for _, rule := range req.Rules {
			i := slices.IndexFunc(defaultAlertRules, func(d AlertRule) bool { return d.ID == rule.ID })
			if i < 0 {
				RespondError(w, http.StatusBadRequest, "unknown alert rule: "+rule.ID)
				return
			}
			if defaultAlertRules[i].Threshold == 0 {
				rule.Threshold = 0
			} else if rule.Threshold < 1 || rule.Threshold > 100 {
				RespondError(w, http.StatusBadRequest, "the threshold must be between 1 and 100 percent")
				return
			}
			if defaultAlertRules[i].Minutes == 0 {
				rule.Minutes = 0
			} else if rule.Minutes < 1 || rule.Minutes > 1440 {
				RespondError(w, http.StatusBadRequest, "the duration must be between 1 and 1440 minutes")
				return
			}
			saved[rule.ID] = rule
		}
		value, _ := json.Marshal(saved)
		if _, err := orch.Queries().SetSetting(r.Context(), db.SetSettingParams{Key: alertRulesKey, Value: string(value)}); err != nil {
			RespondError(w, http.StatusInternalServerError, "could not save the alert rules")
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "update_alert_rules", TargetType: "notifications", TargetID: alertRulesKey, TargetName: "Alert rules",
			Metadata: map[string]any{"rules": saved},
		})
		respond(w, r)
	})
}
