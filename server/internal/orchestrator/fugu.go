package orchestrator

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

const (
	defaultFuguImage = "ghcr.io/gettako/fugu:0.3.0-rc.1@sha256:fcfee949947fa83fe52d6f6ad013c107d94c9dc48eaeb742186e218340f5ba28"
	// The newest commit of main. Nodes download it again after each update of Tako.
	nightlyFuguImage = "ghcr.io/gettako/fugu:nightly"
	// Straight from CrowdSec, never a copy of ours. The digest is the version that was tested.
	defaultFuguEngineImage = "docker.io/crowdsecurity/crowdsec:v1.8.3@sha256:37c8e8120838a18e1e27e1cd175764018143121972f3934ae801129fcc3c3c42"

	// The first start downloads two images and the rules.
	fuguApplyTimeout = 30 * time.Minute
	fuguEventDays    = 14
	// An attack must not fill the disk before the days are over, nor push out what happened to the
	// other services.
	fuguMaxEvents           = 100_000
	fuguMaxEventsPerService = 20_000

	fuguPending = "The node has not taken the last change yet."
)

// FuguSettings is how Fugu treats one service.
type FuguSettings struct {
	Mode    string `json:"mode"`    // off, monitor or block
	Profile string `json:"profile"` // standard or strict
	// FailClosed refuses requests while Fugu or, in block mode, CrowdSec is down.
	FailClosed bool `json:"failClosed"`
	// Ban is how long an address stays out after repeated attacks, such as 30m or 4h. Empty: never.
	Ban        string          `json:"ban"`
	Exclusions []FuguExclusion `json:"exclusions"`
	// strictUntil is the end of a trial of the strict profile, in Unix milliseconds.
	strictUntil int64
}

// FuguExclusion switches a rule off for a path, or for all below it when the path ends in /*.
type FuguExclusion struct {
	Path string `json:"path"`
	Rule string `json:"rule"`
	// Field limits it to one field, as an event names it, such as ARGS.content.
	Field string `json:"field,omitempty"`
}

var (
	fuguBan  = regexp.MustCompile(`^([1-9][0-9]{0,4})[mh]$`)
	fuguRule = regexp.MustCompile(`^(native_rule:[0-9]{1,9}|[A-Za-z0-9_./-]+)$`)
	// ARGS alone stands for a field whose name Fugu does not show, and the names are no fields.
	fuguField = regexp.MustCompile(`^[A-Z_]+\.[A-Za-z0-9_.\[\]-]{1,64}$`)
)

// Check refuses what Fugu would refuse, because one mistake there keeps the policy of the whole
// node from changing. It writes single addresses as networks.
func (s *FuguSettings) Check() error {
	if !slices.Contains([]string{"off", "monitor", "block"}, s.Mode) {
		return errors.New("mode must be off, monitor or block")
	}
	if !slices.Contains([]string{"standard", "strict"}, s.Profile) {
		return errors.New("profile must be standard or strict")
	}
	if s.Ban != "" {
		m := fuguBan.FindStringSubmatch(s.Ban)
		if m == nil {
			return errors.New("ban must look like 30m or 4h")
		}
		if n, _ := strconv.Atoi(m[1]); n > 65535 {
			return errors.New("ban is too long")
		}
	}
	if s.Exclusions == nil {
		s.Exclusions = []FuguExclusion{}
	}
	for _, e := range s.Exclusions {
		path := e.Path
		if strings.HasSuffix(path, "/*") {
			path = strings.TrimSuffix(path, "*")
		}
		if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "*?#") {
			return fmt.Errorf("path %q must look like /notes or /notes/*", e.Path)
		}
		if !fuguRule.MatchString(e.Rule) {
			return fmt.Errorf("rule %q is not a name from an event", e.Rule)
		}
		if e.Field != "" && (!fuguField.MatchString(e.Field) || strings.Contains(e.Field, "_NAMES.")) {
			return fmt.Errorf("field %q must look like ARGS.content", e.Field)
		}
	}
	return nil
}

// FuguSettings returns the settings of a service, and false when it never had any.
func (o *Orchestrator) FuguSettings(ctx context.Context, serviceID string) (FuguSettings, bool, error) {
	s := FuguSettings{Mode: "off", Profile: "standard", Exclusions: []FuguExclusion{}}
	var raw string
	err := o.db.QueryRowContext(ctx, "SELECT settings FROM service_fugu WHERE service_id = ?", serviceID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s, false, nil
	}
	if err != nil {
		return s, false, err
	}
	return s, true, json.Unmarshal([]byte(raw), &s)
}

const sameFuguCheck = "settings ->> '$.mode' IS excluded.settings ->> '$.mode' AND settings ->> '$.profile' IS excluded.settings ->> '$.profile'"

// SetFuguSettings stores checked settings. RequestFuguChange brings them to the node.
func (o *Orchestrator) SetFuguSettings(ctx context.Context, serviceID string, s FuguSettings) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	// A trial of the strict profile is about the mode and profile it began with.
	if _, err = o.db.ExecContext(ctx, `DELETE FROM fugu_strict_finds WHERE service_id = ?1 AND EXISTS (SELECT 1 FROM service_fugu
		WHERE service_id = ?1 AND (settings ->> '$.mode' IS NOT ?2 ->> '$.mode' OR settings ->> '$.profile' IS NOT ?2 ->> '$.profile'))`, serviceID, string(raw)); err != nil {
		return err
	}
	// Fugu forgets the bans of a service when its mode or ban changes.
	if _, err = o.db.ExecContext(ctx, `INSERT INTO service_fugu (service_id, settings, bans_from, settings_from) VALUES (?1, ?2, ?3, ?3)
		ON CONFLICT(service_id) DO UPDATE SET settings = excluded.settings, bans_from = iif(
			settings ->> '$.mode' IS excluded.settings ->> '$.mode' AND settings ->> '$.ban' IS excluded.settings ->> '$.ban', bans_from, excluded.bans_from),
			settings_from = iif(`+sameFuguCheck+`, settings_from, excluded.settings_from),
			strict_from = iif(`+sameFuguCheck+`, strict_from, 0), strict_until = iif(`+sameFuguCheck+`, strict_until, 0)`,
		serviceID, string(raw), now); err != nil {
		return err
	}
	// The ones an operator set have nothing to do with these.
	_, err = o.db.ExecContext(ctx, `UPDATE fugu_bans SET ended_at = ?2 WHERE service_id = ?1 AND ended_at = 0 AND manual = 0 AND until > ?2
		AND since < (SELECT bans_from FROM service_fugu WHERE service_id = ?1)`, serviceID, now)
	return err
}

// FuguNode is how Fugu is doing on a node.
type FuguNode struct {
	Installed bool `json:"installed"`
	// Applying is true while the node changes to what is stored here.
	Applying bool `json:"applying"`
	// Queued is true while another change waits for the end of that one.
	Queued bool `json:"queued"`
	// Removing is true until Fugu is gone. Requests are still checked, and bans hold.
	Removing bool `json:"removing"`
	// Error is what is wrong now, or why the installation failed. Empty while everything works.
	Error string `json:"error"`
	// Health is "running", "degraded", "engine_down" while Fugu cannot reach CrowdSec, or "down".
	// Degraded means that the last change did not arrive, or that an outage of CrowdSec ended less
	// than fuguOutageShows ago. Empty without Fugu.
	Health string `json:"health,omitempty"`
	// HealthSince is missing until the next heartbeat after a change.
	HealthSince *time.Time `json:"healthSince,omitempty"`
	// Usage is what the containers use now, by "fugu" and "crowdsec". One without a recent sample is
	// missing.
	Usage map[string]FuguUsage `json:"usage"`
	Rules FuguRules            `json:"rules"`
	// Update is missing on a node without Fugu, and when the image cannot change without Tako.
	Update *AddonUpdate `json:"update,omitempty"`
	// Pending means that the first try to bring the last change to the node is not over.
	Pending bool `json:"-"`
}

// FuguRules says how the node's daily look for new detection rules went.
type FuguRules struct {
	// CheckedAt is the last time it worked, missing until then.
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
}

// FuguUsage is what one container uses. 100 percent is one core.
type FuguUsage struct {
	CPUPercent   float64 `json:"cpuPercent"`
	MemoryUsedMB int64   `json:"memoryUsedMb"`
	at           time.Time
}

// fuguOutageShows is how long a node stays degraded after CrowdSec came back. Requests passed
// unchecked, and one that fails again and again is never down for long.
const fuguOutageShows = 5 * time.Minute

func (o *Orchestrator) FuguNode(ctx context.Context, nodeID string) (FuguNode, error) {
	n := FuguNode{Usage: map[string]FuguUsage{}}
	var applied, status, engine, health string
	var since, engineUp int64
	err := o.db.QueryRowContext(ctx, "SELECT error, status, engine_down, health, health_since, engine_up_at FROM node_fugu WHERE node_id = ?", nodeID).
		Scan(&applied, &status, &engine, &health, &since, &engineUp)
	if errors.Is(err, sql.ErrNoRows) {
		if failed := o.fuguSync(nodeID).failed.Load(); failed != nil {
			n.Error = "Fugu was not installed: " + *failed
		}
		return n, nil
	}
	if err != nil {
		return n, err
	}
	s := o.fuguSync(nodeID)
	n.Installed, n.Applying, n.Queued, n.Removing = true, s.running.Load() > 0, s.waits(), s.removes.Load()
	switch {
	case status == "crowdsec is not running":
		n.Health = "engine_down"
	case status != "running" && status != "":
		n.Health = "down"
	case engine != "":
		n.Health = "engine_down"
	case applied != "" || time.Since(time.UnixMilli(engineUp)) < fuguOutageShows:
		n.Health = "degraded"
	default:
		n.Health = "running"
	}
	if n.Health == health {
		at := time.UnixMilli(since).UTC()
		n.HealthSince = &at
	}
	if status != "running" && status != "" {
		status = "On the node, " + status + "."
	} else {
		status = ""
	}
	if engine != "" {
		engine = "Fugu cannot reach CrowdSec. Requests pass without a check, or are refused where you chose that."
	}
	n.Update = s.addon.update(newFuguRequest().Image)
	n.Error, n.Pending = cmp.Or(applied, status, engine), applied == fuguPending && n.Applying
	if rules := s.rules.Load(); rules != nil {
		n.Rules = *rules
	}
	if last := s.usage.Load(); last != nil {
		for name, u := range *last {
			if time.Since(u.at) <= TelemetryFreshness {
				n.Usage[name] = u
			}
		}
	}
	return n, nil
}

// noteFuguHealth remembers since when Fugu is as it is. A change that is under way does not count.
func (o *Orchestrator) noteFuguHealth(ctx context.Context, nodeID string) error {
	n, err := o.FuguNode(ctx, nodeID)
	if err != nil || !n.Installed || n.Pending {
		return err
	}
	now := time.Now().UnixMilli()
	if n.Health == "running" {
		// Fugu tells of an outage only when it had something to ask.
		res, err := o.db.ExecContext(ctx, "UPDATE node_fugu SET engine_up_at = ? WHERE node_id = ? AND health = 'engine_down'", now, nodeID)
		if err != nil {
			return err
		}
		if ended, _ := res.RowsAffected(); ended > 0 {
			n.Health = "degraded"
		}
	}
	_, err = o.db.ExecContext(ctx, "UPDATE node_fugu SET health = ?1, health_since = ?2 WHERE node_id = ?3 AND health != ?1", n.Health, now, nodeID)
	return err
}

// FuguState is what the list of nodes shows: the health, "applying", "unknown" while the node does
// not answer, and empty without Fugu.
func (o *Orchestrator) FuguState(ctx context.Context, nodeID string) string {
	n, err := o.FuguNode(ctx, nodeID)
	switch {
	case err != nil:
		log.Printf("[orchestrator] could not read the state of Fugu on %s: %v", nodeID, err)
		return "unknown"
	case !n.Installed:
		return ""
	case o.GetAgentSession(nodeID) == nil:
		return "unknown"
	case n.Pending:
		return "applying"
	}
	return n.Health
}

// InstallFugu notes that a node runs Fugu, and starts it there in the background. FuguNode tells how
// it went.
func (o *Orchestrator) InstallFugu(ctx context.Context, nodeID string) error {
	res, err := o.db.ExecContext(ctx, "INSERT OR IGNORE INTO node_fugu (node_id) VALUES (?)", nodeID)
	if err != nil {
		return err
	}
	if added, err := res.RowsAffected(); err != nil || added == 0 {
		o.RequestFuguSync(nodeID)
		return err
	}
	s := o.fuguSync(nodeID)
	s.failed.Store(nil)
	s.addon.forget()
	s.running.Add(1)
	go func() {
		defer s.running.Add(-1)
		if err := o.firstFuguSync(context.Background(), nodeID); err != nil {
			log.Printf("[orchestrator] could not install Fugu on %s: %v", nodeID, err)
		}
	}()
	return nil
}

// firstFuguSync takes everything back when it fails. A node that cannot do that keeps what it has,
// and is tried again.
func (o *Orchestrator) firstFuguSync(ctx context.Context, nodeID string) error {
	s := o.fuguSync(nodeID)
	defer s.start()()
	err := o.syncFuguLocked(ctx, nodeID, true)
	if err == nil {
		return nil
	}
	why := err.Error()
	s.failed.Store(&why)
	if back := o.removeFuguLocked(ctx, nodeID, false); back != nil {
		s.failed.Store(nil)
		return fmt.Errorf("%w, and it could not be taken back: %w", err, back)
	}
	return err
}

// RemoveFugu leads every route of the node past Fugu, and then removes it and CrowdSec. Unless
// purged, the services keep their settings and events, and the node keeps CrowdSec's data.
func (o *Orchestrator) RemoveFugu(ctx context.Context, nodeID string, purge bool) (err error) {
	s := o.fuguSync(nodeID)
	s.removes.Store(true)
	defer s.removes.Store(false)
	defer s.start()()
	defer func() {
		if err != nil {
			log.Printf("[orchestrator] could not remove Fugu from %s: %v", nodeID, err)
			o.RequestFuguSync(nodeID) // some routes may be past Fugu already
		}
	}()
	return o.removeFuguLocked(ctx, nodeID, purge)
}

func (o *Orchestrator) removeFuguLocked(ctx context.Context, nodeID string, purge bool) (err error) {
	req := newFuguRequest()
	req.Remove, req.Purge = true, purge
	var stale []string
	for range 2 {
		if stale, err = o.sendFugu(ctx, nodeID, req); err != nil {
			return err
		}
		if len(stale) == 0 {
			return o.forgetFugu(ctx, nodeID, purge)
		}
		if err := o.sendFuguRoutes(ctx, nodeID, stale); err != nil {
			return err
		}
	}
	return fmt.Errorf("these services still go through Fugu: %s", strings.Join(stale, ", "))
}

func (o *Orchestrator) forgetFugu(ctx context.Context, nodeID string, purge bool) error {
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	statements := []string{
		"DELETE FROM node_fugu WHERE node_id = ?",
		"DELETE FROM fugu_bans WHERE service_id IN (SELECT id FROM services WHERE node_id = ?)",
	}
	if purge {
		statements = append(statements,
			"DELETE FROM service_fugu WHERE service_id IN (SELECT id FROM services WHERE node_id = ?)",
			"DELETE FROM fugu_events WHERE service_id IN (SELECT id FROM services WHERE node_id = ?)",
			"DELETE FROM fugu_strict_finds WHERE service_id IN (SELECT id FROM services WHERE node_id = ?)")
	}
	for _, s := range statements {
		if _, err := tx.ExecContext(ctx, s, nodeID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// fuguRequest is what the agent takes after "fugu:".
type fuguRequest struct {
	Remove bool `json:"remove,omitempty"`
	// Purge also removes the volumes and images.
	Purge       bool            `json:"purge,omitempty"`
	Image       string          `json:"image"`
	EngineImage string          `json:"engineImage"`
	Strict      bool            `json:"strict"`
	Revision    int64           `json:"revision"`
	Policy      json.RawMessage `json:"policy,omitempty"`
	// Protection names the services whose routes go through Fugu, and whether they fail closed.
	Protection map[string]bool `json:"protection"`
}

func newFuguRequest() fuguRequest {
	return fuguRequest{
		Image:       cmp.Or(os.Getenv("TAKO_FUGU_IMAGE"), ofChannel(defaultFuguImage, nightlyFuguImage)),
		EngineImage: cmp.Or(os.Getenv("TAKO_FUGU_CROWDSEC_IMAGE"), defaultFuguEngineImage),
	}
}

func ofChannel(stable, nightly string) string {
	if buildinfo.Channel == "stable" {
		return stable
	}
	return nightly
}

// fuguPolicy is the file Fugu reads. The addresses of the services are in their routes.
type fuguPolicy struct {
	Revision int64 `json:"revision"`
	// TrustedProxies stand in front of Traefik, such as a CDN.
	TrustedProxies []string `json:"trusted_proxies,omitempty"`
	// Branding is only sent when it is off, so that a Fugu from before it keeps accepting the policy.
	Branding *bool `json:"branding,omitempty"`
	// Rules are only sent when there are any, for the same reason.
	Rules []fuguPolicyRule `json:"rules,omitempty"`
	// Lists are the addresses of countries and networks that the rules take, packed.
	Lists    map[string]string      `json:"lists,omitempty"`
	Services map[string]fuguService `json:"services"`
}

type fuguService struct {
	Mode       string          `json:"mode"`
	Profile    string          `json:"profile"`
	Exclusions []FuguExclusion `json:"exclusions,omitempty"`
	Ban        string          `json:"ban,omitempty"`
	FailClosed bool            `json:"fail_closed,omitempty"`
	// A Fugu from before these two keeps accepting the policy while there are none.
	Bans   []fuguShutOut `json:"bans,omitempty"`
	Lifted []string      `json:"lifted,omitempty"`
	// TryStrictUntil is in seconds, and missing without a trial for the same reason.
	TryStrictUntil int64 `json:"try_strict_until,omitempty"`
}

// fuguSync makes changes on one node follow each other.
type fuguSync struct {
	mu      sync.Mutex
	running atomic.Int32 // with those that wait
	busy    atomic.Bool  // one holds mu
	carries atomic.Bool  // new bans wait for carryFuguBans
	removes atomic.Bool  // the last request was to remove Fugu, and it is not over
	// queued says that a requested change waits for its turn. It reads the settings once it begins,
	// so it covers all that were saved until then, and no other has to wait.
	queue   sync.Mutex
	queued  bool
	forced  bool
	ended   atomic.Int64 // Unix seconds
	worked  atomic.Int64 // the end of the last change that worked, in Unix milliseconds
	usage   atomic.Pointer[map[string]FuguUsage]
	history fuguUsageHistory
	checks  fuguCheckHistory
	rules   atomic.Pointer[FuguRules]
	failed  atomic.Pointer[string] // why the installation was taken back
	addon   addon
}

func (o *Orchestrator) fuguSync(nodeID string) *fuguSync {
	v, _ := o.fuguSyncs.LoadOrStore(nodeID, &fuguSync{})
	return v.(*fuguSync)
}

func (s *fuguSync) start() (end func()) {
	s.running.Add(1)
	s.mu.Lock()
	s.busy.Store(true)
	return func() {
		s.busy.Store(false)
		s.ended.Store(time.Now().Unix())
		s.mu.Unlock()
		s.running.Add(-1)
	}
}

// RequestFuguSync brings a node to what is stored, in the background, also when it was sent that
// before. FuguNode tells how it went.
func (o *Orchestrator) RequestFuguSync(nodeID string) { o.requestFuguSync(nodeID, true) }

// RequestFuguChange is RequestFuguSync after settings were saved. It leaves a node alone that has
// them already.
func (o *Orchestrator) RequestFuguChange(nodeID string) { o.requestFuguSync(nodeID, false) }

func (o *Orchestrator) requestFuguSync(nodeID string, force bool) {
	s := o.fuguSync(nodeID)
	s.queue.Lock()
	defer s.queue.Unlock()
	s.forced = s.forced || force
	if s.queued {
		return
	}
	s.queued = true
	s.running.Add(1) // from now on, not only once the goroutine runs
	go func() {
		defer s.running.Add(-1)
		defer s.start()()
		s.queue.Lock()
		force := s.forced
		s.queued, s.forced = false, false
		s.queue.Unlock()
		if err := o.syncFuguAgain(context.Background(), nodeID, force); err != nil {
			log.Printf("[orchestrator] could not bring Fugu on %s up to date: %v", nodeID, err)
		}
	}()
}

// syncFuguAgain also sends what failed before.
func (o *Orchestrator) syncFuguAgain(ctx context.Context, nodeID string, force bool) error {
	if !force {
		err := o.db.QueryRowContext(ctx, "SELECT error != '' FROM node_fugu WHERE node_id = ?", nodeID).Scan(&force)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return o.syncFuguLocked(ctx, nodeID, force)
}

// waits says whether a change waits for the end of another.
func (s *fuguSync) waits() bool {
	s.queue.Lock()
	defer s.queue.Unlock()
	return s.queued && s.busy.Load()
}

// SyncAllFugu brings every node with Fugu in line with what is stored for all of them, in the
// background.
func (o *Orchestrator) SyncAllFugu(ctx context.Context) error {
	rows, err := o.db.QueryContext(ctx, "SELECT node_id FROM node_fugu")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var nodeID string
		if err := rows.Scan(&nodeID); err != nil {
			return err
		}
		o.RequestFuguChange(nodeID)
	}
	return rows.Err()
}

// syncFugu does nothing on a node without Fugu. Unless forced, it also skips a node that was sent
// this policy before, and returns what came of that.
func (o *Orchestrator) syncFugu(ctx context.Context, nodeID string, force bool) error {
	defer o.fuguSync(nodeID).start()()
	return o.syncFuguLocked(ctx, nodeID, force)
}

func (o *Orchestrator) syncFuguLocked(ctx context.Context, nodeID string, force bool) error {
	var stored, before string
	req := newFuguRequest()
	err := o.db.QueryRowContext(ctx, "SELECT revision, policy, error FROM node_fugu WHERE node_id = ?", nodeID).Scan(&req.Revision, &stored, &before)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	services, err := o.fuguServices(ctx, nodeID)
	if err != nil {
		return err
	}
	policy := fuguPolicy{Services: map[string]fuguService{}}
	if policy.TrustedProxies, err = o.fuguTrustedProxies(ctx); err != nil {
		return err
	}
	if branding := o.pageBranding(ctx); !branding {
		policy.Branding = &branding
	}
	req.Protection = map[string]bool{}
	for slug, s := range services {
		trial := s.strictUntil > time.Now().UnixMilli()
		service := fuguService{Mode: s.Mode, Profile: s.Profile, Exclusions: s.Exclusions, Ban: s.Ban, FailClosed: s.FailClosed}
		if trial {
			service.TryStrictUntil = s.strictUntil / 1000
		}
		policy.Services[slug] = service
		if s.Mode != "off" {
			req.Protection[slug] = s.FailClosed
			req.Strict = req.Strict || s.Profile == "strict" || trial
		}
	}
	if err := o.addFuguRules(ctx, nodeID, &policy); err != nil {
		return err
	}
	if err := o.addFuguBans(ctx, services, policy); err != nil {
		return err
	}
	// What is stored covers the protection too, which is not in the policy.
	content, err := json.Marshal([]any{policy, req.Protection})
	if err != nil {
		return err
	}
	if string(content) != stored {
		req.Revision++
		if _, err := o.db.ExecContext(ctx, "UPDATE node_fugu SET revision = ?, policy = ?, error = ? WHERE node_id = ?",
			req.Revision, string(content), fuguPending, nodeID); err != nil {
			return err
		}
	} else if !force {
		if before != "" {
			return errors.New(before)
		}
		return nil
	}
	policy.Revision = req.Revision
	if req.Policy, err = json.Marshal(policy); err != nil {
		return err
	}

	stale, err := o.sendFugu(ctx, nodeID, req)
	if err == nil {
		err = o.sendFuguRoutes(ctx, nodeID, stale)
	}
	// The last report is from before this change.
	note := ""
	if err != nil {
		note = err.Error()
	}
	if _, dbErr := o.db.ExecContext(context.WithoutCancel(ctx), "UPDATE node_fugu SET error = ?, status = '' WHERE node_id = ?", note, nodeID); dbErr != nil {
		return errors.Join(err, dbErr)
	}
	if err != nil {
		return err
	}
	// The agent reached CrowdSec just now. Fugu notices only with the next request to it.
	o.fuguSync(nodeID).worked.Store(time.Now().UnixMilli())
	_, err = o.db.ExecContext(context.WithoutCancel(ctx), "UPDATE node_fugu SET engine_down = '' WHERE node_id = ?", nodeID)
	return err
}

// fuguTrustedProxies are the networks of Cloudflare, once an admin turned that on, and those of
// TAKO_FUGU_TRUSTED_PROXIES, separated by commas. Without them a CDN counts as one visitor, and a ban
// shuts out everybody behind it.
func (o *Orchestrator) fuguTrustedProxies(ctx context.Context) ([]string, error) {
	out, _, err := o.CloudflareNetworks(ctx)
	if err != nil {
		return nil, err
	}
	for text := range strings.SplitSeq(os.Getenv("TAKO_FUGU_TRUSTED_PROXIES"), ",") {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		network, err := fuguNetwork(text)
		if err != nil {
			return nil, fmt.Errorf("TAKO_FUGU_TRUSTED_PROXIES: %w", err)
		}
		if !slices.Contains(out, network) {
			out = append(out, network)
		}
	}
	return out, nil
}

// fuguNetwork writes a single address as a network, which is all Fugu reads.
func fuguNetwork(text string) (string, error) {
	if addr, err := netip.ParseAddr(text); err == nil && addr.Zone() == "" {
		text = netip.PrefixFrom(addr, addr.BitLen()).String()
	}
	if _, err := netip.ParsePrefix(text); err != nil {
		return "", fmt.Errorf("%q is not an address or network", text)
	}
	return text, nil
}

// fuguBeforeDeploy has the node know the service before a route to it is written. Trouble only stops
// the deployment of a service that must not run without Fugu.
func (o *Orchestrator) fuguBeforeDeploy(ctx context.Context, srv db.Service) error {
	err := o.syncFugu(ctx, srv.NodeID, false)
	missing, missErr := o.fuguMissing(ctx, srv.ID, srv.NodeID)
	if missErr != nil {
		return missErr
	}
	if missing {
		return errors.New("Fugu is not installed there")
	}
	if s, _, setErr := o.FuguSettings(ctx, srv.ID); setErr != nil || err == nil || s.Mode == "off" || !s.FailClosed {
		return setErr
	}
	return o.syncFugu(ctx, srv.NodeID, true)
}

// fuguOnNode finds the services s of node ?1.
const fuguOnNode = `(s.node_id = ?1 OR s.id IN (
	SELECT service_id FROM deployments WHERE move_to = ?1 AND status IN ('queued', 'building', 'deploying')))`

// fuguServices returns the settings of the services on a node, and of those that move there.
func (o *Orchestrator) fuguServices(ctx context.Context, nodeID string) (map[string]FuguSettings, error) {
	rows, err := o.db.QueryContext(ctx, `SELECT s.slug, f.settings, f.strict_until FROM services s JOIN service_fugu f ON f.service_id = s.id
		WHERE `+fuguOnNode, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]FuguSettings{}
	for rows.Next() {
		var slug, raw string
		var s FuguSettings
		if err := rows.Scan(&slug, &raw, &s.strictUntil); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			return nil, fmt.Errorf("the Fugu settings of %s: %w", slug, err)
		}
		out[slug] = s
	}
	return out, rows.Err()
}

func (o *Orchestrator) sendFugu(ctx context.Context, nodeID string, req fuguRequest) (stale []string, err error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	msg, err := o.DispatchContainerActionWithResult(ctx, nodeID, "tako-fugu", "fugu:"+string(raw), fuguApplyTimeout)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unsupported action") {
			return nil, errors.New("the agent of this node is too old for Fugu. Update it first")
		}
		return nil, err
	}
	var res struct{ Stale []string }
	if err := json.Unmarshal([]byte(msg), &res); err != nil {
		return nil, fmt.Errorf("unexpected answer from the agent: %w", err)
	}
	return res.Stale, nil
}

// fuguRoutesTake is how long Traefik may need to use new routes. It reads files that change shortly
// after each other only every 2 seconds.
var fuguRoutesTake = 3 * time.Second

// sendFuguRoutes has the node write the routes of these services again, and returns once they are
// in use.
func (o *Orchestrator) sendFuguRoutes(ctx context.Context, nodeID string, slugs []string) error {
	var errs []error
	written := false
	for _, slug := range slugs {
		var id string
		err := o.db.QueryRowContext(ctx, "SELECT id FROM services WHERE node_id = ? AND slug = ? AND status != 'stopped'", nodeID, slug).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			continue // it is moving here or gone; its deploy or removal writes the route
		}
		if err == nil {
			err = o.SyncServiceRoutes(ctx, id)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("the routes of %s: %w", slug, err))
			continue
		}
		written = true
	}
	if written {
		select {
		case <-ctx.Done():
			errs = append(errs, ctx.Err())
		case <-time.After(fuguRoutesTake):
		}
	}
	return errors.Join(errs...)
}

// FuguProtected returns the names of the services that Fugu watches or protects, by node.
func (o *Orchestrator) FuguProtected(ctx context.Context) (map[string][]string, error) {
	rows, err := o.db.QueryContext(ctx, `SELECT s.node_id, s.name FROM services s JOIN service_fugu f ON f.service_id = s.id
		WHERE json_extract(f.settings, '$.mode') != 'off' ORDER BY s.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var node, name string
		if err := rows.Scan(&node, &name); err != nil {
			return nil, err
		}
		out[node] = append(out[node], name)
	}
	return out, rows.Err()
}

// fuguMissing says whether a service would stand without the Fugu it must not run without.
func (o *Orchestrator) fuguMissing(ctx context.Context, serviceID, nodeID string) (bool, error) {
	s, _, err := o.FuguSettings(ctx, serviceID)
	if err != nil || s.Mode == "off" || !s.FailClosed {
		return false, err
	}
	node, err := o.FuguNode(ctx, nodeID)
	return !node.Installed, err
}

// takeFuguUsage notes what Fugu's containers use, and returns the containers of the services.
func (o *Orchestrator) takeFuguUsage(nodeID string, all []*takov1.ContainerTelemetry) []*takov1.ContainerTelemetry {
	usage := map[string]FuguUsage{}
	rest := slices.DeleteFunc(slices.Clone(all), func(c *takov1.ContainerTelemetry) bool {
		name, ours := fuguContainers[c.GetName()]
		if ours && name != "" {
			usage[name] = FuguUsage{CPUPercent: c.GetCpuPercent(), MemoryUsedMB: c.GetMemoryUsedMb(), at: time.Now()}
		}
		return ours
	})
	if len(usage) > 0 {
		s := o.fuguSync(nodeID)
		s.usage.Store(&usage)
		s.history.add(time.Now(), usage)
	}
	return rest
}

var fuguContainers = map[string]string{
	"tako-fugu": "fugu", "tako-fugu-crowdsec": "crowdsec", takoProName: "",
	// While one takes over from another.
	"tako-fugu-next": "", "tako-fugu-crowdsec-next": "", "tako-fugu-crowdsec-former": "",
}

// fuguLine is a line of Fugu's log.
type fuguLine struct {
	ID        string          `json:"id"`
	TS        time.Time       `json:"ts"`
	Action    string          `json:"action"`
	Service   string          `json:"service"`
	ClientIP  string          `json:"client_ip"`
	Method    string          `json:"method"`
	Host      string          `json:"host"`
	Path      string          `json:"path"`
	Query     string          `json:"query"`
	UserAgent string          `json:"user_agent"`
	Rules     json.RawMessage `json:"rules"`
	EngineMs  *int64          `json:"engine_ms"`
	Detail    string          `json:"detail"`
	TookMs    fuguTimes       `json:"took_ms"`
	// Matches are requests by the id of the rule that decided them.
	Matches map[string]int64 `json:"matches"`
}

// fuguGroupPause is how long a visitor has to stop before the same attack counts as a new one.
const fuguGroupPause = 30 * time.Minute

// The rules of the OWASP Core Rule Set that look for an attack. The first three digits are its kind.
var fuguCoreRule = regexp.MustCompile(`^(native_rule:9[1-4][0-4])\d{3}$`)

// fuguAttack is the kind of attack that events are grouped by, from the first rule that tells it.
func fuguAttack(raw json.RawMessage) string {
	var rules []FuguMatch
	if json.Unmarshal(raw, &rules) != nil || len(rules) == 0 {
		return ""
	}
	for _, r := range rules {
		if m := fuguCoreRule.FindStringSubmatch(r.Name); m != nil {
			return m[1]
		}
		if strings.HasPrefix(r.Name, "crowdsecurity/vpatch-") {
			return r.Name
		}
	}
	return rules[0].Name
}

// recordFugu stores what an agent reports about Fugu. A line may come twice.
func (o *Orchestrator) recordFugu(ctx context.Context, nodeID string, req *takov1.HeartbeatRequest) error {
	if _, err := o.db.ExecContext(ctx, "UPDATE node_fugu SET status = ?1 WHERE node_id = ?2 AND status != ?1", req.GetFuguStatus(), nodeID); err != nil {
		return err
	}
	rules := FuguRules{Error: req.GetFuguRulesError()}
	if at := req.GetFuguRulesAt(); at > 0 {
		t := time.Unix(at, 0).UTC()
		rules.CheckedAt = &t
	}
	o.fuguSync(nodeID).rules.Store(&rules)
	if err := o.repairFugu(ctx, nodeID); err != nil {
		return err
	}
	if err := o.endFuguStrictTrials(ctx, nodeID); err != nil {
		return err
	}
	if len(req.GetFuguLog()) == 0 {
		return nil
	}
	if err := o.recordFuguStrictFinds(ctx, nodeID, req); err != nil {
		return err
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	services := map[string]string{}
	banned, caught := false, false
	for _, raw := range req.GetFuguLog() {
		var l fuguLine
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		if l.Action == "checks" {
			o.fuguSync(nodeID).checks.add(time.Now(), l)
			continue
		}
		if l.Action == "rule_matches" {
			if err := addFuguMatches(ctx, tx, nodeID, l); err != nil {
				return err
			}
			continue
		}
		if l.Action == "engine_up" {
			if _, err := tx.ExecContext(ctx, "UPDATE node_fugu SET engine_up_at = ? WHERE node_id = ? AND engine_down != ''", min(l.TS.UnixMilli(), time.Now().UnixMilli()), nodeID); err != nil {
				return err
			}
		}
		if l.Action == "engine_down" || l.Action == "engine_up" || l.Action == "started" {
			down := ""
			if l.Action == "engine_down" && l.TS.UnixMilli() > o.fuguSync(nodeID).worked.Load() {
				down = l.Detail
			}
			if _, err := tx.ExecContext(ctx, "UPDATE node_fugu SET engine_down = ? WHERE node_id = ?", down, nodeID); err != nil {
				return err
			}
		}
		if l.ID == "" || l.Service == "" || strings.HasPrefix(l.Action, "strict_") || o.fuguTests.ours(l.ID, l.Path) {
			continue
		}
		service, known := services[l.Service]
		if !known {
			err := tx.QueryRowContext(ctx, "SELECT id FROM services WHERE node_id = ? AND slug = ?", nodeID, l.Service).Scan(&service)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			services[l.Service] = service
		}
		if service == "" {
			continue // it was removed since
		}
		if l.Action == "banned" {
			added, err := recordFuguBan(ctx, tx, service, l)
			if err != nil {
				return err
			}
			banned = banned || added
		}
		if len(l.Rules) == 0 {
			l.Rules = json.RawMessage("[]")
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO fugu_events (id, service_id, at, action, client_ip, method, host, path, query, user_agent, rules, engine_ms, attack, group_id)
			VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, COALESCE((
				SELECT iif(at >= ?3 - ?14, group_id, NULL) FROM fugu_events
				WHERE service_id = ?2 AND client_ip = ?5 AND action = ?4 AND attack = ?13 ORDER BY seq DESC LIMIT 1), ?1))`,
			l.ID, service, l.TS.UnixMilli(), l.Action, l.ClientIP, l.Method, l.Host, l.Path, l.Query, l.UserAgent, string(l.Rules), l.EngineMs,
			fuguAttack(l.Rules), fuguGroupPause.Milliseconds()); err != nil {
			return err
		}
		caught = true
	}
	for _, service := range services {
		if _, err := tx.ExecContext(ctx, `DELETE FROM fugu_events WHERE service_id = ?1 AND seq <= (
			SELECT seq FROM fugu_events WHERE service_id = ?1 ORDER BY seq DESC LIMIT 1 OFFSET ?2)`, service, fuguMaxEventsPerService); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM fugu_events WHERE seq <= (SELECT MAX(seq) FROM fugu_events) - ?", fuguMaxEvents); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if caught {
		o.bus.Publish(events.Event{Type: events.EventFuguCaught, Payload: struct{}{}})
	}
	if banned {
		o.carryFuguBans(nodeID)
		return o.carryFuguShares(ctx)
	}
	return nil
}

// fuguRepairAfter is how long a node with trouble is left alone between two attempts.
var fuguRepairAfter = time.Minute

// repairFugu tries again when the last change failed or a container is gone.
func (o *Orchestrator) repairFugu(ctx context.Context, nodeID string) error {
	var broken bool
	err := o.db.QueryRowContext(ctx, "SELECT error != '' OR status != 'running' FROM node_fugu WHERE node_id = ?", nodeID).Scan(&broken)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	s := o.fuguSync(nodeID)
	if broken && s.running.Load() == 0 && time.Since(time.Unix(s.ended.Load(), 0)) >= fuguRepairAfter {
		o.RequestFuguSync(nodeID)
	}
	return nil
}

// FuguEvent is a request Fugu stopped or would have stopped.
type FuguEvent struct {
	Seq int64  `json:"seq"`
	ID  string `json:"id"`
	// The service and its project, for a list of several services.
	ServiceID   string `json:"serviceId"`
	ServiceName string `json:"serviceName"`
	ProjectID   string `json:"projectId"`

	At       time.Time `json:"at"`
	Action   string    `json:"action"`
	ClientIP string    `json:"clientIp"`
	// Where the address is, looked up when the event is read and never stored.
	Country string `json:"country,omitempty"`
	ASN     int    `json:"asn,omitempty"`
	ASOwner string `json:"asOwner,omitempty"`
	Method  string `json:"method"`
	Host    string `json:"host"`
	Path    string `json:"path"`
	// Both are there when a rule matched. Fugu leaves credentials out of the query.
	Query     string `json:"query,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	// Rules are what matched, with the names of the fields and never their content.
	Rules []FuguMatch `json:"rules"`
	// EngineMs is how long the check took.
	EngineMs *int64 `json:"engineMs,omitempty"`
	// GroupID is the same for repeats of an attack: one visitor, service, result and kind, without a long pause.
	GroupID string `json:"groupId,omitempty"`
	// Count and Since are of the group, in a grouped list. Since is the time of its first event.
	Count int        `json:"count,omitempty"`
	Since *time.Time `json:"since,omitempty"`
}

// FuguHour counts the events of an hour.
type FuguHour struct {
	At time.Time `json:"at"`
	// Stopped requests did not reach the service, the others did.
	Stopped int `json:"stopped"`
	// Banned are the stopped ones that began a ban.
	Banned int `json:"banned"`
	Passed int `json:"passed"`
}

// FuguCountry counts the events from the addresses of a country.
type FuguCountry struct {
	Country   string `json:"country"`
	Events    int    `json:"events"`
	Addresses int    `json:"addresses"`
}

type FuguMatch struct {
	Name      string   `json:"name"`
	Variables []string `json:"variables"`
}

// FuguFilter chooses events. Its zero value takes the newest of all services.
type FuguFilter struct {
	ServiceID string
	// Result is "blocked", "banned", "passed" or empty for all.
	Result string
	// Search is part of an address, a host with its path and query, a user agent or a rule.
	Search string
	// Country is the ISO code of where the address is.
	Country string
	// addresses are those of the country as a JSON list, or empty for all.
	addresses string
	// Before is the seq of the oldest event the caller has.
	Before int64
	// ID takes only this event.
	ID string
	// GroupID takes only the events of a group.
	GroupID string
	// Grouped takes only the newest event of each group, with its count.
	Grouped bool
}

// Check refuses a result or a country that cannot exist.
func (f FuguFilter) Check() error {
	if _, ok := fuguResults[f.Result]; !ok {
		return errors.New("result must be blocked, banned or passed")
	}
	if f.Country != "" && !countryCode.MatchString(f.Country) {
		return errors.New("country must be a code of two capital letters")
	}
	return nil
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

const fuguBlocked = "'blocked', 'engine_timeout_blocked', 'engine_unavailable_blocked', 'memory_full_blocked', 'body_too_large_blocked'"

var fuguResults = map[string]string{
	"":        "1",
	"blocked": "e.action IN (" + fuguBlocked + ")",
	"banned":  "e.action = 'banned'",
	"passed":  "e.action NOT IN (" + fuguBlocked + ", 'banned')",
}

const selectFuguEvents = `SELECT e.seq, e.id, s.id, s.name, s.project_id, e.at, e.action, e.client_ip, e.method, e.host, e.path, e.query, e.user_agent, e.rules, e.engine_ms, e.group_id
	FROM fugu_events e JOIN services s ON s.id = e.service_id`

// where is the condition for all of the filter but Before.
func (f FuguFilter) where() (string, []any) {
	return `(?5 = 'null' OR e.client_ip IN (SELECT value FROM json_each(?5))) AND (?1 = '' OR e.service_id = ?1) AND (?2 = '' OR e.group_id = ?2) AND (?4 = '' OR e.id = ?4)
		AND (?3 = '' OR instr(lower(e.client_ip || char(10) || e.host || e.path || iif(e.query = '', '', '?' || e.query) || char(10) || e.user_agent || char(10) || e.rules), lower(?3)) > 0)
		AND ` + fuguResults[f.Result], []any{f.ServiceID, f.GroupID, f.Search, f.ID, cmp.Or(f.addresses, "null")}
}

// FuguEvents returns the newest events that match.
func (o *Orchestrator) FuguEvents(ctx context.Context, f FuguFilter, limit int) ([]FuguEvent, error) {
	if err := f.Check(); err != nil {
		return nil, err
	}
	if err := o.findFuguCountry(ctx, &f); err != nil {
		return nil, err
	}
	where, args := f.where()
	args = append(args, f.Before, limit)
	if !f.Grouped {
		rows, err := o.db.QueryContext(ctx, selectFuguEvents+" WHERE "+where+" AND (?6 = 0 OR e.seq < ?6) ORDER BY e.seq DESC LIMIT ?7", args...)
		if err != nil {
			return nil, err
		}
		return scanFuguEvents(rows)
	}
	return o.fuguGroups(ctx, where, args)
}

func (o *Orchestrator) fuguGroups(ctx context.Context, where string, args []any) ([]FuguEvent, error) {
	type group struct {
		count int
		since time.Time
	}
	groups := map[int64]group{}
	newest := `SELECT MAX(e.seq) AS seq, COUNT(*) AS n, MIN(e.at) AS since FROM fugu_events e WHERE ` + where + `
		GROUP BY e.group_id HAVING ?6 = 0 OR MAX(e.seq) < ?6 ORDER BY 1 DESC LIMIT ?7`
	rows, err := o.db.QueryContext(ctx, newest, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seqs := []int64{}
	for rows.Next() {
		var seq, since int64
		var g group
		if err := rows.Scan(&seq, &g.count, &since); err != nil {
			return nil, err
		}
		g.since = time.UnixMilli(since).UTC()
		groups[seq] = g
		seqs = append(seqs, seq)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	list, err := json.Marshal(seqs)
	if err != nil {
		return nil, err
	}
	events, err := o.db.QueryContext(ctx, selectFuguEvents+" WHERE e.seq IN (SELECT value FROM json_each(?)) ORDER BY e.seq DESC", string(list))
	if err != nil {
		return nil, err
	}
	out, err := scanFuguEvents(events)
	for i := range out {
		g := groups[out[i].Seq]
		out[i].Count, out[i].Since = g.count, &g.since
	}
	return out, err
}

// findFuguCountry looks up which addresses are in the country of the filter. No event holds its country.
func (o *Orchestrator) findFuguCountry(ctx context.Context, f *FuguFilter) error {
	if f.Country == "" {
		return nil
	}
	rows, err := o.db.QueryContext(ctx, "SELECT DISTINCT client_ip FROM fugu_events")
	if err != nil {
		return err
	}
	defer rows.Close()
	found := []string{}
	for rows.Next() {
		var address string
		if err := rows.Scan(&address); err != nil {
			return err
		}
		if o.countryOfAddress(address) == f.Country {
			found = append(found, address)
		}
	}
	list, err := json.Marshal(found)
	f.addresses = string(list)
	return errors.Join(err, rows.Err())
}

func (o *Orchestrator) countryOfAddress(address string) string {
	if fn := o.countryOf.Load(); fn != nil {
		return (*fn)(address)
	}
	return ""
}

// FuguAddressService is a service that an address was caught at.
type FuguAddressService struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
	Events    int    `json:"events"`
}

// FuguAddressHistory is what an address was caught with here, as far as the events are kept.
type FuguAddressHistory struct {
	Events int `json:"events"`
	// Services are those with the most events first.
	Services  []FuguAddressService `json:"services"`
	FirstSeen *time.Time           `json:"firstSeen,omitempty"`
	LastSeen  *time.Time           `json:"lastSeen,omitempty"`
}

func (o *Orchestrator) FuguAddressHistory(ctx context.Context, address string) (FuguAddressHistory, error) {
	out := FuguAddressHistory{Services: []FuguAddressService{}}
	rows, err := o.db.QueryContext(ctx, `SELECT s.id, s.name, s.project_id, COUNT(*), MIN(e.at), MAX(e.at) FROM fugu_events e JOIN services s ON s.id = e.service_id
		WHERE e.client_ip = ? GROUP BY s.id ORDER BY 4 DESC, s.name`, address)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var s FuguAddressService
		var first, last int64
		if err := rows.Scan(&s.ID, &s.Name, &s.ProjectID, &s.Events, &first, &last); err != nil {
			return out, err
		}
		from, to := time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		if out.FirstSeen == nil || from.Before(*out.FirstSeen) {
			out.FirstSeen = &from
		}
		if out.LastSeen == nil || to.After(*out.LastSeen) {
			out.LastSeen = &to
		}
		out.Events += s.Events
		out.Services = append(out.Services, s)
	}
	return out, rows.Err()
}

// FuguCountries counts the events that match since a time by the country of their address, most
// first. Addresses without a known country are left out.
func (o *Orchestrator) FuguCountries(ctx context.Context, f FuguFilter, since time.Time, limit int) ([]FuguCountry, error) {
	if err := f.Check(); err != nil {
		return nil, err
	}
	if err := o.findFuguCountry(ctx, &f); err != nil {
		return nil, err
	}
	where, args := f.where()
	rows, err := o.db.QueryContext(ctx, "SELECT e.client_ip, COUNT(*) FROM fugu_events e WHERE "+where+" AND e.at >= ?6 GROUP BY 1", append(args, since.UnixMilli())...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]FuguCountry{}
	for rows.Next() {
		var address string
		var events int
		if err := rows.Scan(&address, &events); err != nil {
			return nil, err
		}
		if code := o.countryOfAddress(address); code != "" {
			c := counts[code]
			counts[code] = FuguCountry{Country: code, Events: c.Events + events, Addresses: c.Addresses + 1}
		}
	}
	out := slices.SortedFunc(maps.Values(counts), func(a, b FuguCountry) int {
		return cmp.Or(b.Events-a.Events, b.Addresses-a.Addresses, strings.Compare(a.Country, b.Country))
	})
	if out == nil {
		out = []FuguCountry{}
	}
	return out[:min(limit, len(out))], rows.Err()
}

// FuguSource counts the requests that Fugu caught from an address.
type FuguSource struct {
	Address string `json:"address"`
	Country string `json:"country,omitempty"`
	ASOwner string `json:"asOwner,omitempty"`
	Events  int    `json:"events"`
}

// FuguSources are the addresses with the most requests in a time.
type FuguSources struct {
	// Requests counts all that are still kept of that time, so a reader can tell what is missing.
	Requests  int          `json:"requests"`
	Addresses []FuguSource `json:"addresses"`
}

// FuguSources leaves out the event of a ban, which is no request of its own. An empty project means all.
func (o *Orchestrator) FuguSources(ctx context.Context, project string, from, until time.Time, limit int) (FuguSources, error) {
	out := FuguSources{Addresses: []FuguSource{}}
	rows, err := o.db.QueryContext(ctx, `SELECT e.client_ip, COUNT(*), SUM(COUNT(*)) OVER () FROM fugu_events e JOIN services s ON s.id = e.service_id JOIN projects p ON p.id = s.project_id
		WHERE e.at >= ? AND e.at < ? AND (?3 = '' OR p.name = ?3) AND e.action NOT IN ('banned', 'would_ban') GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT ?4`,
		from.UnixMilli(), until.UnixMilli(), project, limit)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var s FuguSource
		if err := rows.Scan(&s.Address, &s.Events, &out.Requests); err != nil {
			return out, err
		}
		out.Addresses = append(out.Addresses, s)
	}
	return out, rows.Err()
}

// FuguHours counts the events that match in each hour since a time. An hour without any is left out.
func (o *Orchestrator) FuguHours(ctx context.Context, f FuguFilter, since time.Time) ([]FuguHour, error) {
	if err := f.Check(); err != nil {
		return nil, err
	}
	if err := o.findFuguCountry(ctx, &f); err != nil {
		return nil, err
	}
	const hour = int64(time.Hour / time.Millisecond)
	where, args := f.where()
	rows, err := o.db.QueryContext(ctx, `SELECT e.at / ?6, COUNT(*), COALESCE(SUM(`+fuguResults["passed"]+`), 0), COALESCE(SUM(`+fuguResults["banned"]+`), 0) FROM fugu_events e
		WHERE `+where+` AND e.at >= ?7 GROUP BY 1 ORDER BY 1`, append(args, hour, since.UnixMilli())...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FuguHour{}
	for rows.Next() {
		var at int64
		var all int
		var h FuguHour
		if err := rows.Scan(&at, &all, &h.Passed, &h.Banned); err != nil {
			return nil, err
		}
		h.At, h.Stopped = time.UnixMilli(at*hour).UTC(), all-h.Passed
		out = append(out, h)
	}
	return out, rows.Err()
}

func scanFuguEvents(rows *sql.Rows) ([]FuguEvent, error) {
	defer rows.Close()
	out := []FuguEvent{}
	for rows.Next() {
		var e FuguEvent
		var at int64
		var rules string
		if err := rows.Scan(&e.Seq, &e.ID, &e.ServiceID, &e.ServiceName, &e.ProjectID, &at, &e.Action, &e.ClientIP, &e.Method, &e.Host, &e.Path, &e.Query, &e.UserAgent, &rules, &e.EngineMs, &e.GroupID); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(rules), &e.Rules); err != nil {
			return nil, err
		}
		e.At = time.UnixMilli(at).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// FuguInUse says whether a node has Fugu, or events of one are left.
func (o *Orchestrator) FuguInUse(ctx context.Context) (used bool, err error) {
	err = o.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM node_fugu) OR EXISTS (SELECT 1 FROM fugu_events)").Scan(&used)
	return used, err
}

const fuguEventDaysKey = "fugu_event_days"

// FuguMaxEventDays is the longest that events can be kept.
const FuguMaxEventDays = 365

// fuguKeeps is the number of days that events are kept: what was set in the console, or else
// TAKO_FUGU_EVENT_DAYS, or else 14.
func fuguKeeps(ctx context.Context, conn *sql.DB) (int, error) {
	var text string
	err := conn.QueryRowContext(ctx, "SELECT value FROM cluster_settings WHERE key = ?", fuguEventDaysKey).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		text, err = os.Getenv("TAKO_FUGU_EVENT_DAYS"), nil
	}
	if err != nil {
		return 0, err
	}
	if days, err := strconv.Atoi(text); err == nil && days > 0 {
		return days, nil
	}
	return fuguEventDays, nil
}

// FuguEventDays is the number of days that events are kept.
func (o *Orchestrator) FuguEventDays(ctx context.Context) (int, error) { return fuguKeeps(ctx, o.db) }

// SetFuguEventDays deletes what is older at once.
func (o *Orchestrator) SetFuguEventDays(ctx context.Context, days int) error {
	if _, err := o.Queries().SetSetting(ctx, db.SetSettingParams{Key: fuguEventDaysKey, Value: strconv.Itoa(days)}); err != nil {
		return err
	}
	return NewRetentionCleaner(o.db, nil, nil).pruneFugu(ctx, time.Now())
}

func (c *RetentionCleaner) pruneFugu(ctx context.Context, now time.Time) error {
	days, err := fuguKeeps(ctx, c.db)
	if err != nil {
		return err
	}
	for _, table := range []string{"fugu_events", "fugu_strict_finds"} {
		if _, err := c.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE at < ?", now.AddDate(0, 0, -days).UnixMilli()); err != nil {
			return err
		}
	}
	// The Live page still finds the requests of the last day that a ban refused.
	dayAgo := now.AddDate(0, 0, -1).UnixMilli()
	if _, err = c.db.ExecContext(ctx, "DELETE FROM fugu_bans WHERE until < ?", dayAgo); err != nil {
		return err
	}
	_, err = c.db.ExecContext(ctx, "DELETE FROM fugu_rules WHERE until != 0 AND until < ?", dayAgo)
	return err
}

// FuguForgotten is how the deletion of all about an address went.
type FuguForgotten struct {
	Events int64 `json:"events"`
	// Failed names the nodes whose CrowdSec still has its alerts of the address.
	Failed []FuguForgetFailure `json:"failed"`
}

type FuguForgetFailure struct {
	Node  string `json:"node"`
	Error string `json:"error"`
}

// ForgetFuguAddress deletes the events of an address here, and the alerts of CrowdSec on each node.
func (o *Orchestrator) ForgetFuguAddress(ctx context.Context, address netip.Addr) (FuguForgotten, error) {
	out := FuguForgotten{Failed: []FuguForgetFailure{}}
	res, err := o.db.ExecContext(ctx, "DELETE FROM fugu_events WHERE client_ip = ?", address.String())
	if err != nil {
		return out, err
	}
	if out.Events, err = res.RowsAffected(); err != nil {
		return out, err
	}
	if _, err := o.db.ExecContext(ctx, "DELETE FROM fugu_strict_finds WHERE client_ip = ?", address.String()); err != nil {
		return out, err
	}
	// One that goes on needs its address.
	now := time.Now().UnixMilli()
	if _, err := o.db.ExecContext(ctx, "DELETE FROM fugu_bans WHERE address = ? AND until <= ?", fuguFrom(address).String(), now); err != nil {
		return out, err
	}
	rows, err := o.db.QueryContext(ctx, "SELECT n.id, n.name FROM node_fugu f JOIN nodes n ON n.id = f.node_id ORDER BY n.name")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var mu sync.Mutex
	var wait sync.WaitGroup
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return out, err
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := o.DispatchContainerActionWithResult(ctx, id, "tako-fugu-crowdsec", "fugu-forget:"+address.String(), 30*time.Second)
			if err == nil {
				return
			}
			text := err.Error()
			if strings.HasPrefix(text, "unsupported action") {
				text = "the node's agent is too old for this, update the node first"
			}
			mu.Lock()
			defer mu.Unlock()
			out.Failed = append(out.Failed, FuguForgetFailure{Node: name, Error: text})
		}()
	}
	wait.Wait()
	slices.SortFunc(out.Failed, func(a, b FuguForgetFailure) int { return cmp.Compare(a.Node, b.Node) })
	return out, rows.Err()
}
