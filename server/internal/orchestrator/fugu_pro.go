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
	"sync"
	"sync/atomic"
	"time"

	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

// Tako Pro is a closed program in a container beside the master. It gets the events that are here
// anyway and gives reports, a review and alerts. Its licence is its own business: nothing in Tako
// depends on it, and neither does the protection.

const (
	fuguProName         = "tako-fugu-pro"
	defaultFuguProImage = "ghcr.io/gettako/fugu-pro:0.1.0"
	fuguProPublished    = false            // whether that image can be downloaded
	fuguProKey          = "fugu_pro"       // that it is installed, and the token
	fuguProStateKey     = "fugu_pro_state" // what it asked to keep
	fuguProBatch        = 2000
)

// ErrNoFuguPro means that Tako Pro is not installed.
var ErrNoFuguPro = errors.New("Tako Pro is not installed")

// FuguPro is how Tako Pro is doing.
type FuguPro struct {
	// Available is whether there is an image to install.
	Available bool `json:"available"`
	Installed bool `json:"installed"`
	// Applying is true while it is installed or updated.
	Applying bool   `json:"applying"`
	Error    string `json:"error"`
	// InstallationID is what a licence is made out to.
	InstallationID string `json:"installationId"`
	// Status is its own report, missing until the first one.
	Status map[string]any `json:"status,omitempty"`
}

type fuguPro struct {
	url    string     // for tests
	mu     sync.Mutex // one exchange at a time
	busy   atomic.Int32
	report atomic.Pointer[fuguProReport]

	// These need mu.
	sent   time.Time // the last try to start it
	cursor int64
	took   map[string][]string // which channels took a message that others refused
	told   []string
}

type fuguProReport struct {
	err    string
	status map[string]any
}

type fuguProSetting struct {
	Token string `json:"token"` // encrypted
}

// FuguInstallationID names this installation by the key of its certificate authority. That key is in
// every snapshot, so a restored master keeps its ID and a fresh one gets another.
func (o *Orchestrator) FuguInstallationID() string {
	if o.pki == nil {
		return ""
	}
	sum := sha256.Sum256(o.pki.CAPublicKey())
	return hex.EncodeToString(sum[:16])
}

func (o *Orchestrator) setting(ctx context.Context, key string) (string, error) {
	row, err := o.Queries().GetSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return row.Value, err
}

func (o *Orchestrator) FuguPro(ctx context.Context) (FuguPro, error) {
	raw, err := o.setting(ctx, fuguProKey)
	p := FuguPro{Available: fuguProPublished || os.Getenv("TAKO_FUGU_PRO_IMAGE") != "", Installed: raw != "", Applying: o.fuguPro.busy.Load() > 0, InstallationID: o.FuguInstallationID()}
	if last := o.fuguPro.report.Load(); last != nil && p.Installed {
		p.Error, p.Status = last.err, last.status
	}
	return p, err
}

// InstallFuguPro starts it on the master's node, in the background.
func (o *Orchestrator) InstallFuguPro(ctx context.Context) error {
	if _, err := o.fuguProToken(ctx, true); err != nil {
		return err
	}
	o.fuguPro.busy.Add(1)
	go func() {
		defer o.fuguPro.busy.Add(-1)
		o.fuguPro.mu.Lock()
		o.fuguPro.sent = time.Time{}
		o.fuguPro.mu.Unlock()
		o.tickFuguPro(context.Background())
	}()
	return nil
}

// fuguProToken returns the token both share, empty when it is not installed. Services of the
// operator are on the same network, and without the token they could ask it too.
func (o *Orchestrator) fuguProToken(ctx context.Context, install bool) (string, error) {
	raw, err := o.setting(ctx, fuguProKey)
	if err != nil || raw == "" && !install {
		return "", err
	}
	var s fuguProSetting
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
		_, err = o.Queries().SetSetting(ctx, db.SetSettingParams{Key: fuguProKey, Value: string(value)})
	}
	return token, err
}

// fuguProRequest is what the agent takes after "fugu-pro:".
type fuguProRequest struct {
	Remove bool   `json:"remove,omitempty"`
	Purge  bool   `json:"purge,omitempty"`
	Image  string `json:"image"`
	Token  string `json:"token,omitempty"`
}

func (o *Orchestrator) sendFuguPro(ctx context.Context, req fuguProRequest) error {
	req.Image = cmp.Or(os.Getenv("TAKO_FUGU_PRO_IMAGE"), defaultFuguProImage)
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	_, err = o.DispatchContainerActionWithResult(ctx, o.MasterNodeID(), fuguProName, "fugu-pro:"+string(raw), fuguApplyTimeout)
	return err
}

// RemoveFuguPro removes the program. Unless purged, its statistics stay on the node and the licence
// stays here.
func (o *Orchestrator) RemoveFuguPro(ctx context.Context, purge bool) error {
	p := &o.fuguPro
	p.busy.Add(1)
	defer p.busy.Add(-1)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := o.sendFuguPro(ctx, fuguProRequest{Remove: true, Purge: purge}); err != nil {
		return err
	}
	keys := []string{fuguProKey}
	if purge {
		keys = append(keys, fuguProStateKey)
	}
	for _, key := range keys {
		if err := o.Queries().DeleteSetting(ctx, key); err != nil {
			return err
		}
	}
	p.report.Store(nil)
	p.sent, p.cursor, p.took, p.told = time.Time{}, 0, nil, nil
	return nil
}

// StartFuguPro exchanges news with Tako Pro while it is installed.
func (o *Orchestrator) StartFuguPro(ctx context.Context, every time.Duration) {
	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				o.tickFuguPro(ctx)
			}
		}
	}()
}

type fuguProService struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Project    string          `json:"project"`
	Exclusions []FuguExclusion `json:"exclusions"`
}

type fuguProTick struct {
	InstallationID string           `json:"installationId"`
	State          json.RawMessage  `json:"state,omitempty"`
	NodesInUse     int              `json:"nodesInUse"`
	Services       []fuguProService `json:"services"`
	LastSeq        int64            `json:"lastSeq"`
	Events         []FuguEvent      `json:"events"`
	Told           []string         `json:"told"`
}

type fuguProAnswer struct {
	// Cursor is the seq of the last event it took. It is -1 when it wants none.
	Cursor   int64           `json:"cursor"`
	State    json.RawMessage `json:"state"`
	Status   map[string]any  `json:"status"`
	Messages []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"messages"`
}

func (o *Orchestrator) tickFuguPro(ctx context.Context) {
	p := &o.fuguPro
	p.mu.Lock()
	defer p.mu.Unlock()
	token, err := o.fuguProToken(ctx, false)
	if err == nil && token == "" {
		return
	}
	// The first time also brings a new image after an update of Tako.
	var startErr error
	if err == nil && p.sent.IsZero() {
		startErr = o.startFuguPro(ctx, token)
	}
	if err == nil {
		err = o.exchangeFuguPro(ctx, token) // it may run although it could not be updated
	}
	if err != nil && ctx.Err() == nil && !p.sent.IsZero() && time.Since(p.sent) >= fuguRepairAfter {
		if startErr = o.startFuguPro(ctx, token); startErr == nil {
			err = o.exchangeFuguPro(ctx, token)
		}
	}
	if err != nil && startErr != nil {
		err = startErr
	}
	if err == nil || ctx.Err() != nil {
		return
	}
	next := fuguProReport{err: err.Error()}
	if last := p.report.Load(); last != nil {
		next.status = last.status
		if last.err == next.err {
			return
		}
	}
	p.report.Store(&next)
	log.Printf("[orchestrator] Tako Pro: %v", err)
}

func (o *Orchestrator) startFuguPro(ctx context.Context, token string) error {
	o.fuguPro.busy.Add(1)
	defer o.fuguPro.busy.Add(-1)
	if o.GetAgentSession(o.MasterNodeID()) == nil {
		return errors.New("the agent on the master's node is offline")
	}
	defer func() { o.fuguPro.sent = time.Now() }()
	return o.sendFuguPro(ctx, fuguProRequest{Token: token})
}

// exchangeFuguPro repeats until it has every event.
func (o *Orchestrator) exchangeFuguPro(ctx context.Context, token string) error {
	p := &o.fuguPro
	for {
		t := fuguProTick{InstallationID: o.FuguInstallationID(), Told: append([]string{}, p.told...)}
		state, err := o.setting(ctx, fuguProStateKey)
		if err != nil {
			return err
		}
		if state != "" {
			t.State = json.RawMessage(state)
		}
		if err := o.fillFuguProTick(ctx, &t); err != nil {
			return err
		}
		body, err := json.Marshal(t)
		if err != nil {
			return err
		}
		res, err := o.askFuguPro(ctx, token, http.MethodPost, "/tick", body)
		if err != nil {
			return err
		}
		var a fuguProAnswer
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
			if _, err := o.Queries().SetSetting(ctx, db.SetSettingParams{Key: fuguProStateKey, Value: string(a.State)}); err != nil {
				return err
			}
		}
		more := a.Cursor >= 0 && a.Cursor < t.LastSeq && a.Cursor != p.cursor
		p.cursor, p.told = a.Cursor, nil
		p.report.Store(&fuguProReport{status: a.Status})
		var alertErr error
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

func (o *Orchestrator) fillFuguProTick(ctx context.Context, t *fuguProTick) error {
	err := o.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT s.node_id) FROM services s JOIN service_fugu f ON f.service_id = s.id
		JOIN node_fugu n ON n.node_id = s.node_id WHERE json_extract(f.settings, '$.mode') != 'off'`).Scan(&t.NodesInUse)
	if err != nil {
		return err
	}
	if err := o.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM fugu_events").Scan(&t.LastSeq); err != nil {
		return err
	}
	if t.Services, err = o.fuguProServices(ctx); err != nil {
		return err
	}
	t.Events = []FuguEvent{}
	if o.fuguPro.cursor < 0 {
		return nil
	}
	rows, err := o.db.QueryContext(ctx, selectFuguEvents+" WHERE e.seq > ? ORDER BY e.seq LIMIT ?", o.fuguPro.cursor, fuguProBatch)
	if err != nil {
		return err
	}
	t.Events, err = scanFuguEvents(rows)
	for i := range t.Events {
		t.Events[i].Query, t.Events[i].UserAgent = "", "" // it has no use for them
	}
	return err
}

func (o *Orchestrator) fuguProServices(ctx context.Context) ([]fuguProService, error) {
	rows, err := o.db.QueryContext(ctx, `SELECT s.id, s.name, p.name, COALESCE(json_extract(f.settings, '$.exclusions'), '[]')
		FROM services s JOIN projects p ON p.id = s.project_id LEFT JOIN service_fugu f ON f.service_id = s.id
		WHERE s.type != 'database' ORDER BY s.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []fuguProService{}
	for rows.Next() {
		var s fuguProService
		var raw string
		if err := rows.Scan(&s.ID, &s.Name, &s.Project, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &s.Exclusions); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

var fuguProClient = &http.Client{Timeout: 40 * time.Second}

func (o *Orchestrator) askFuguPro(ctx context.Context, token, method, path string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, cmp.Or(o.fuguPro.url, "http://"+fuguProName+":8490")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := fuguProClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Tako Pro does not answer: %w", errors.Unwrap(err))
	}
	return res, nil
}

// AskFuguPro passes a request of the console on. What it changed is stored before this returns.
func (o *Orchestrator) AskFuguPro(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	token, err := o.fuguProToken(ctx, false)
	if err != nil {
		return nil, err
	}
	if token == "" {
		return nil, ErrNoFuguPro
	}
	raw, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	res, err := o.askFuguPro(ctx, token, method, path, raw)
	if err == nil && method != http.MethodGet {
		o.tickFuguPro(context.WithoutCancel(ctx))
	}
	return res, err
}
