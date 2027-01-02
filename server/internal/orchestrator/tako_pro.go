package orchestrator

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

// Tako Pro is a closed program in a container beside the master. It gets the events that are here
// anyway and gives reports, a review and alerts. Its license is its own business: nothing in Tako
// depends on it, and neither does the protection.

const (
	takoProName         = "tako-pro"
	defaultTakoProImage = "ghcr.io/gettako/tako-pro:0.4.0-rc.1@sha256:aedf0c1deae11c30b21d6e68d2de598ca45cc0b807a8c4711cc49a503ed1ddef"
	nightlyTakoProImage = "ghcr.io/gettako/tako-pro:nightly"
	takoProPublished    = true             // whether that image can be downloaded
	takoProKey          = "tako_pro"       // that it is installed, and the token
	takoProStateKey     = "tako_pro_state" // what it asked to keep
	takoProUntilKey     = "tako_pro_until" // when the license ends, in Unix seconds
	takoProBatch        = 2000
)

// ErrNoTakoPro means that Tako Pro is not installed.
var ErrNoTakoPro = errors.New("Tako Pro is not installed")

// TakoPro is how Tako Pro is doing.
type TakoPro struct {
	// Available is whether there is an image to install.
	Available bool `json:"available"`
	Installed bool `json:"installed"`
	// Applying is true while it is installed or updated.
	Applying bool   `json:"applying"`
	Error    string `json:"error"`
	// InstallationID is what a license is made out to.
	InstallationID string `json:"installationId"`
	// Status is its own report, missing until the first one.
	Status map[string]any `json:"status,omitempty"`
	// Update is missing while it is not installed, and when the image cannot change without Tako.
	Update *AddonUpdate `json:"update,omitempty"`
}

type takoPro struct {
	url    string     // for tests
	routes string     // for tests: where the routes of the status pages are
	mu     sync.Mutex // one exchange at a time
	busy   atomic.Int32
	report atomic.Pointer[takoProReport]
	addon  addon

	// These need mu.
	sent   time.Time // the last try to start it
	cursor int64
	took   map[string][]string // which channels took a message that others refused
	told   []string
	ruled  *bool // whether the nodes have the rules that need a license
}

type takoProReport struct {
	err    string
	status map[string]any
}

type takoProSetting struct {
	Token string `json:"token"` // encrypted
}

// FuguInstallationID names this installation by the key of its certificate authority. That key is in
// every snapshot, so a restored master keeps its ID and a fresh one gets another.
func (o *Orchestrator) FuguInstallationID() string {
	if o.pki == nil {
		return ""
	}
	sum := sha256.Sum256(o.pki.InstallationPublicKey())
	return hex.EncodeToString(sum[:16])
}

func (o *Orchestrator) setting(ctx context.Context, key string) (string, error) {
	row, err := o.Queries().GetSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return row.Value, err
}

func (o *Orchestrator) TakoPro(ctx context.Context) (TakoPro, error) {
	raw, err := o.setting(ctx, takoProKey)
	p := TakoPro{Available: takoProPublished || os.Getenv("TAKO_PRO_IMAGE") != "", Installed: raw != "", Applying: o.takoPro.busy.Load() > 0, InstallationID: o.FuguInstallationID()}
	if p.Installed {
		p.Update = o.takoPro.addon.update(takoProImage())
	}
	if last := o.takoPro.report.Load(); last != nil && p.Installed {
		p.Error, p.Status = last.err, last.status
	}
	return p, err
}

// InstallTakoPro starts it on the master's node, in the background.
func (o *Orchestrator) InstallTakoPro(ctx context.Context) error {
	if _, err := o.takoProToken(ctx, true); err != nil {
		return err
	}
	o.takoPro.addon.forget()
	o.takoPro.busy.Add(1)
	go func() {
		defer o.takoPro.busy.Add(-1)
		o.takoPro.mu.Lock()
		o.takoPro.sent = time.Time{}
		o.takoPro.mu.Unlock()
		o.tickTakoPro(context.Background())
	}()
	return nil
}

// takoProToken returns the token both share, empty when it is not installed. Services of the
// operator are on the same network, and without the token they could ask it too.
func (o *Orchestrator) takoProToken(ctx context.Context, install bool) (string, error) {
	raw, err := o.setting(ctx, takoProKey)
	if err != nil || raw == "" && !install {
		return "", err
	}
	var s takoProSetting
	if raw != "" && json.Unmarshal([]byte(raw), &s) == nil {
		if token, err := security.Decrypt(s.Token); err == nil && token != "" {
			return token, nil
		}
		// Restored with another encryption key: a new token is as good.
	}
	token := rand.Text() + rand.Text()
	if s.Token, err = security.Encrypt(token); err != nil {
		return "", err
	}
	value, err := json.Marshal(s)
	if err == nil {
		_, err = o.Queries().SetSetting(ctx, db.SetSettingParams{Key: takoProKey, Value: string(value)})
	}
	return token, err
}

// takoProRequest is what the agent takes after "tako-pro:".
type takoProRequest struct {
	Remove bool   `json:"remove,omitempty"`
	Purge  bool   `json:"purge,omitempty"`
	Image  string `json:"image"`
	Token  string `json:"token,omitempty"`
}

func takoProImage() string {
	return cmp.Or(os.Getenv("TAKO_PRO_IMAGE"), ofChannel(defaultTakoProImage, nightlyTakoProImage))
}

func (o *Orchestrator) sendTakoPro(ctx context.Context, req takoProRequest) error {
	req.Image = takoProImage()
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	_, err = o.DispatchContainerActionWithResult(ctx, o.MasterNodeID(), takoProName, "tako-pro:"+string(raw), fuguApplyTimeout)
	return err
}

// RemoveTakoPro removes the program. Unless purged, its statistics stay on the node and the license
// stays here.
func (o *Orchestrator) RemoveTakoPro(ctx context.Context, purge bool) error {
	p := &o.takoPro
	p.busy.Add(1)
	defer p.busy.Add(-1)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := o.sendTakoPro(ctx, takoProRequest{Remove: true, Purge: purge}); err != nil {
		return err
	}
	keys := []string{takoProKey, takoProUntilKey}
	if purge {
		keys = append(keys, takoProStateKey)
	}
	for _, key := range keys {
		if err := o.Queries().DeleteSetting(ctx, key); err != nil {
			return err
		}
	}
	if err := o.syncStatusPages(ctx, nil); err != nil {
		return err
	}
	p.report.Store(nil)
	p.sent, p.cursor, p.took, p.told = time.Time{}, 0, nil, nil
	p.ruled = nil
	return o.SyncAllFugu(ctx)
}

// StartTakoPro exchanges news with Tako Pro while it is installed.
func (o *Orchestrator) StartTakoPro(ctx context.Context, every time.Duration) {
	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				o.tickTakoPro(ctx)
			}
		}
	}()
}

type takoProService struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Project    string          `json:"project"`
	Health     string          `json:"health,omitempty"`
	Address    string          `json:"address,omitempty"` // where visitors reach it
	Exclusions []FuguExclusion `json:"exclusions"`
}

type takoProVersions struct {
	Tako string `json:"tako,omitempty"`
	Fugu string `json:"fugu,omitempty"`
}

type takoProTick struct {
	InstallationID string           `json:"installationId"`
	State          json.RawMessage  `json:"state,omitempty"`
	NodesInUse     int              `json:"nodesInUse"`
	Versions       takoProVersions  `json:"versions"`
	Services       []takoProService `json:"services"`
	LastSeq        int64            `json:"lastSeq"`
	Events         []FuguEvent      `json:"events"`
	Told           []string         `json:"told"`
	// Mail is the mail server for the status pages. It is null when none was ever set here, which asks
	// for the one that an earlier version stored there, and absent when it cannot be read.
	Mail json.RawMessage `json:"mail,omitempty"`
}

type takoProAnswer struct {
	// Cursor is the seq of the last event it took. It is -1 when it wants none.
	Cursor int64           `json:"cursor"`
	State  json.RawMessage `json:"state"`
	Status map[string]any  `json:"status"`
	// Domains are those of the status pages, none without a license.
	Domains []string `json:"domains"`
	// Mail is the mail server that was set there, if the tick asked for it.
	Mail     *MailServer `json:"mail"`
	Messages []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"messages"`
}

func (o *Orchestrator) tickTakoPro(ctx context.Context) {
	p := &o.takoPro
	p.mu.Lock()
	defer p.mu.Unlock()
	token, err := o.takoProToken(ctx, false)
	if err == nil && token == "" {
		return
	}
	defer func() {
		if err := o.syncTakoProRules(ctx); err != nil && ctx.Err() == nil {
			log.Printf("[orchestrator] the rules of Tako Pro: %v", err)
		}
	}()
	// The first time also brings a new image after an update of Tako.
	var startErr error
	if err == nil && p.sent.IsZero() {
		startErr = o.startTakoPro(ctx, token)
	}
	if err == nil {
		err = o.exchangeTakoPro(ctx, token) // it may run although it could not be updated
	}
	if err != nil && ctx.Err() == nil && !p.sent.IsZero() && time.Since(p.sent) >= fuguRepairAfter {
		if startErr = o.startTakoPro(ctx, token); startErr == nil {
			err = o.exchangeTakoPro(ctx, token)
		}
	}
	if err != nil && startErr != nil {
		err = startErr
	}
	if err == nil || ctx.Err() != nil {
		return
	}
	next := takoProReport{err: err.Error()}
	if last := p.report.Load(); last != nil {
		next.status = last.status
		if last.err == next.err {
			return
		}
	}
	p.report.Store(&next)
	log.Printf("[orchestrator] Tako Pro: %v", err)
}

// keepTakoProEnd stores until when there is a license. Tako Pro may be down, or Tako just started, and
// the rules that need it have to go on.
func (o *Orchestrator) keepTakoProEnd(ctx context.Context, status map[string]any) error {
	end := ""
	if pro, _ := status["pro"].(bool); pro {
		text, _ := status["until"].(string)
		until, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return fmt.Errorf("Tako Pro does not say when the license ends: %w", err)
		}
		end = strconv.FormatInt(until.Unix(), 10)
	}
	before, err := o.setting(ctx, takoProUntilKey)
	if err != nil || end == before {
		return err
	}
	if end == "" {
		return o.Queries().DeleteSetting(ctx, takoProUntilKey)
	}
	_, err = o.Queries().SetSetting(ctx, db.SetSettingParams{Key: takoProUntilKey, Value: end})
	return err
}

// hasTakoPro says whether there is a license now.
func (o *Orchestrator) hasTakoPro(ctx context.Context) (bool, error) {
	raw, err := o.setting(ctx, takoProUntilKey)
	end, _ := strconv.ParseInt(raw, 10, 64)
	return time.Now().Unix() < end, err
}

// syncTakoProRules sends the policies again once a license begins or ends.
func (o *Orchestrator) syncTakoProRules(ctx context.Context) error {
	has, err := o.hasTakoPro(ctx)
	if err != nil {
		return err
	}
	// After a start of Tako, each node gets its policy when it connects.
	if before := o.takoPro.ruled; before != nil && *before != has {
		if err := o.SyncAllFugu(ctx); err != nil {
			return err
		}
	}
	o.takoPro.ruled = &has
	return nil
}

func (o *Orchestrator) startTakoPro(ctx context.Context, token string) error {
	o.takoPro.busy.Add(1)
	defer o.takoPro.busy.Add(-1)
	if o.GetAgentSession(o.MasterNodeID()) == nil {
		return errors.New("the agent on the master's node is offline")
	}
	defer func() { o.takoPro.sent = time.Now() }()
	return o.sendTakoPro(ctx, takoProRequest{Token: token})
}

// exchangeTakoPro repeats until it has every event.
func (o *Orchestrator) exchangeTakoPro(ctx context.Context, token string) error {
	p := &o.takoPro
	for {
		t := takoProTick{InstallationID: o.FuguInstallationID(), Told: append([]string{}, p.told...)}
		state, err := o.setting(ctx, takoProStateKey)
		if err != nil {
			return err
		}
		if state != "" {
			t.State = json.RawMessage(state)
		}
		if err := o.fillTakoProTick(ctx, &t); err != nil {
			return err
		}
		if mail, err := o.MailServer(ctx); err == nil {
			if t.Mail, err = json.Marshal(mail); err != nil {
				return err
			}
		}
		t.Versions.Tako = buildinfo.String()
		if t.NodesInUse > 0 {
			t.Versions.Fugu = imageTag(newFuguRequest().Image)
		}
		body, err := json.Marshal(t)
		if err != nil {
			return err
		}
		res, err := o.askTakoPro(ctx, token, http.MethodPost, "/tick", body)
		if err != nil {
			return err
		}
		var a takoProAnswer
		if res.StatusCode != http.StatusOK {
			err = fmt.Errorf("Tako Pro answers %s", res.Status)
		} else {
			err = json.NewDecoder(res.Body).Decode(&a)
		}
		_ = res.Body.Close()
		if err != nil {
			return err
		}
		if len(a.State) > 0 && string(a.State) != state {
			if _, err := o.Queries().SetSetting(ctx, db.SetSettingParams{Key: takoProStateKey, Value: string(a.State)}); err != nil {
				return err
			}
		}
		more := a.Cursor >= 0 && a.Cursor < t.LastSeq && a.Cursor != p.cursor
		p.cursor, p.told = a.Cursor, nil
		p.report.Store(&takoProReport{status: a.Status})
		if err := o.keepTakoProEnd(ctx, a.Status); err != nil {
			return err
		}
		if a.Mail != nil && a.Mail.Host != "" {
			if err := o.adoptMailServer(ctx, *a.Mail); err != nil {
				return fmt.Errorf("take over the mail server: %w", err)
			}
		}
		var alertErr error
		if err := o.syncStatusPages(ctx, a.Domains); err != nil {
			alertErr = fmt.Errorf("the status pages have no route: %w", err)
		}
		for _, m := range a.Messages {
			took, missed, err := o.SendAlert(ctx, time.Now(), m.Title, m.Body, func(channel string) bool { return !slices.Contains(p.took[m.ID], channel) })
			if err != nil {
				alertErr = err // the events go on, and the message waits
				continue
			}
			if len(missed) == 0 {
				p.told = append(p.told, m.ID)
				delete(p.took, m.ID)
				continue
			}
			if p.took == nil {
				p.took = map[string][]string{}
			}
			p.took[m.ID] = append(p.took[m.ID], took...)
		}
		if !more {
			return alertErr
		}
	}
}

func (o *Orchestrator) fillTakoProTick(ctx context.Context, t *takoProTick) error {
	err := o.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT s.node_id) FROM services s JOIN service_fugu f ON f.service_id = s.id
		JOIN node_fugu n ON n.node_id = s.node_id WHERE json_extract(f.settings, '$.mode') != 'off'`).Scan(&t.NodesInUse)
	if err != nil {
		return err
	}
	if err := o.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM fugu_events").Scan(&t.LastSeq); err != nil {
		return err
	}
	if t.Services, err = o.takoProServices(ctx); err != nil {
		return err
	}
	t.Events = []FuguEvent{}
	if o.takoPro.cursor < 0 {
		return nil
	}
	rows, err := o.db.QueryContext(ctx, selectFuguEvents+" WHERE e.seq > ? ORDER BY e.seq LIMIT ?", o.takoPro.cursor, takoProBatch)
	if err != nil {
		return err
	}
	t.Events, err = scanFuguEvents(rows)
	for i := range t.Events {
		e := &t.Events[i]
		e.Query, e.UserAgent, e.EngineMs, e.GroupID = "", "", nil, "" // it has no use for them
		e.Country = o.countryOfAddress(e.ClientIP)
	}
	return err
}

// imageTag returns the tag of an image, empty when it has none.
func imageTag(image string) string {
	image, _, _ = strings.Cut(image, "@")
	_, tag, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	return tag
}

func (o *Orchestrator) takoProServices(ctx context.Context) ([]takoProService, error) {
	rows, err := o.db.QueryContext(ctx, `SELECT s.id, s.name, p.name, COALESCE(json_extract(f.settings, '$.exclusions'), '[]'),
		COALESCE(d.domain, ''), COALESCE(d.path, ''), COALESCE(d.ssl, 0)
		FROM services s JOIN projects p ON p.id = s.project_id LEFT JOIN service_fugu f ON f.service_id = s.id
		LEFT JOIN service_domains d ON d.id = (SELECT id FROM service_domains WHERE service_id = s.id ORDER BY is_primary DESC, domain LIMIT 1)
		WHERE s.type != 'database' ORDER BY s.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []takoProService{}
	for rows.Next() {
		var s takoProService
		var raw, domain, path string
		var ssl bool
		if err := rows.Scan(&s.ID, &s.Name, &s.Project, &raw, &domain, &path, &ssl); err != nil {
			return nil, err
		}
		if domain != "" {
			scheme := "http://"
			if ssl && !IsWildcardDNSHost(domain) && WhyNoCertificate(domain) == "" {
				scheme = "https://"
			}
			s.Address = scheme + domain + path
		}
		if err := json.Unmarshal([]byte(raw), &s.Exclusions); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close() // whoever records the health may wait for this connection
	for i := range out {
		out[i].Health = o.serviceState(out[i].ID)
	}
	return out, nil
}

// IsTakoProTooOldFor asks for the features right now, because the last report may be from before a
// downgrade. Without a license there are none, and then it refuses what needs one by itself.
func (o *Orchestrator) IsTakoProTooOldFor(ctx context.Context, feature string) (bool, error) {
	token, err := o.takoProToken(ctx, false)
	if err != nil {
		return false, err
	}
	if token == "" {
		return false, ErrNoTakoPro
	}
	res, err := o.askTakoPro(ctx, token, http.MethodGet, "/api/status", nil)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	var status struct {
		Pro      bool     `json:"pro"`
		Features []string `json:"features"`
	}
	if res.StatusCode != http.StatusOK {
		return false, fmt.Errorf("Tako Pro answers %s", res.Status)
	}
	err = json.NewDecoder(res.Body).Decode(&status)
	return status.Pro && !slices.Contains(status.Features, feature), err
}

var takoProClient = &http.Client{Timeout: 40 * time.Second}

func (o *Orchestrator) askTakoPro(ctx context.Context, token, method, path string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, cmp.Or(o.takoPro.url, "http://"+takoProName+":8490")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := takoProClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Tako Pro does not answer: %w", errors.Unwrap(err))
	}
	return res, nil
}

// AskTakoPro passes a request of the console on. What it changed is stored before this returns.
func (o *Orchestrator) AskTakoPro(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	token, err := o.takoProToken(ctx, false)
	if err != nil {
		return nil, err
	}
	if token == "" {
		return nil, ErrNoTakoPro
	}
	raw, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	res, err := o.askTakoPro(ctx, token, method, path, raw)
	if err == nil && method != http.MethodGet {
		o.tickTakoPro(context.WithoutCancel(ctx))
	}
	return res, err
}
