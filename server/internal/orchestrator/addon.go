package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"
)

// Fugu and Tako Pro have a tag on nightly that moves without a new Tako. This looks whether it did,
// and brings the new image to the node.

const (
	addonCheckEvery   = 10 * time.Minute // while someone looks at the console
	addonCheckTimeout = 30 * time.Second
)

var (
	// ErrAddonPinned means that the image is a fixed version.
	ErrAddonPinned = errors.New("this version belongs to the installed Tako, update Tako to get another")
	// ErrAddonOffline means that the node cannot update anything now.
	ErrAddonOffline = errors.New("this node is offline")
	// ErrNoFugu means that the node has no Fugu.
	ErrNoFugu = errors.New("Fugu is not installed on this node")
)

// AddonUpdate says which build of Fugu or Tako Pro runs and whether there is a newer one.
type AddonUpdate struct {
	// Build is the commit it was built from, missing until the first check.
	Build     string `json:"build,omitempty"`
	Available bool   `json:"available"`
	// Checking and Updating are true while that is under way.
	Checking bool `json:"checking"`
	Updating bool `json:"updating"`
	// Error is why the last check or update failed.
	Error string `json:"error,omitempty"`
	// CheckedAt is the end of the last check or update, also of one that failed.
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
}

// addon is one container on one node.
type addon struct {
	mu    sync.Mutex
	state AddonUpdate
}

// movesOn says whether the tag moves to the newest commit. The agent asks the same.
func movesOn(image string) bool {
	return strings.HasSuffix(image, ":nightly") && strings.Contains(image, "/")
}

func (a *addon) update(image string) *AddonUpdate {
	if !movesOn(image) {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	state := a.state
	return &state
}

// forget is for a new installation.
func (a *addon) forget() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state = AddonUpdate{}
}

func (a *addon) change(f func(s *AddonUpdate)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f(&a.state)
}

type addonRequest struct {
	Container string `json:"container"`
	Image     string `json:"image"`
	Download  bool   `json:"download,omitempty"`
}

func (o *Orchestrator) sendAddon(nodeID string, req addonRequest, timeout time.Duration) (string, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	msg, err := o.DispatchContainerActionWithResult(context.Background(), nodeID, req.Container, "addon:"+string(raw), timeout)
	if err != nil && strings.HasPrefix(err.Error(), "unsupported action") {
		return "", errors.New("the node's agent is too old for this, update the node first")
	}
	return msg, err
}

// checkAddon looks in the background, unless it did a short while ago.
func (o *Orchestrator) checkAddon(a *addon, nodeID string, req addonRequest) {
	if !movesOn(req.Image) || o.GetAgentSession(nodeID) == nil {
		return
	}
	due := false
	a.change(func(s *AddonUpdate) {
		due = !s.Checking && !s.Updating && (s.CheckedAt == nil || time.Since(*s.CheckedAt) >= addonCheckEvery)
		s.Checking = s.Checking || due
	})
	if due {
		go o.lookAtAddon(a, nodeID, req)
	}
}

func (o *Orchestrator) lookAtAddon(a *addon, nodeID string, req addonRequest) {
	msg, err := o.sendAddon(nodeID, req, addonCheckTimeout)
	var found struct {
		Build  string `json:"build"`
		Newest bool   `json:"newest"`
	}
	if err == nil {
		err = json.Unmarshal([]byte(msg), &found)
	}
	now := time.Now().UTC()
	a.change(func(s *AddonUpdate) {
		s.Checking, s.CheckedAt = false, &now
		if err != nil {
			s.Error = "Could not look for an update: " + err.Error()
			return
		}
		s.Build, s.Available, s.Error = found.Build, !found.Newest, ""
	})
}

// updateAddon downloads the newest image in the background, and has apply run it. The old one runs
// until then, and stays when the download fails.
func (o *Orchestrator) updateAddon(a *addon, nodeID string, req addonRequest, apply func(context.Context) error) error {
	if !movesOn(req.Image) {
		return ErrAddonPinned
	}
	if o.GetAgentSession(nodeID) == nil {
		return ErrAddonOffline
	}
	started := false
	a.change(func(s *AddonUpdate) {
		started = !s.Updating
		s.Updating, s.Error = true, ""
	})
	if !started {
		return nil
	}
	go func() {
		get := req
		get.Download = true
		_, err := o.sendAddon(nodeID, get, fuguApplyTimeout)
		if err == nil {
			err = apply(context.Background())
		}
		if err != nil {
			log.Printf("[orchestrator] could not update %s on %s: %v", req.Container, nodeID, err)
			now := time.Now().UTC()
			a.change(func(s *AddonUpdate) {
				s.Updating, s.CheckedAt, s.Error = false, &now, "The update failed: "+err.Error()
			})
			return
		}
		a.change(func(s *AddonUpdate) { s.Available = false })
		o.lookAtAddon(a, nodeID, req)
		a.change(func(s *AddonUpdate) { s.Updating = false })
	}()
	return nil
}

func (o *Orchestrator) hasFugu(ctx context.Context, nodeID string) (has bool, err error) {
	err = o.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM node_fugu WHERE node_id = ?)", nodeID).Scan(&has)
	return has, err
}

func fuguAddon() addonRequest {
	return addonRequest{Container: "tako-fugu", Image: newFuguRequest().Image}
}

// CheckFuguUpdate looks for a newer Fugu in the background. FuguNode tells what it found.
func (o *Orchestrator) CheckFuguUpdate(ctx context.Context, nodeID string) {
	s := o.fuguSync(nodeID)
	if has, err := o.hasFugu(ctx, nodeID); err != nil || !has || s.running.Load() > 0 {
		return // the containers may be about to change
	}
	o.checkAddon(&s.addon, nodeID, fuguAddon())
}

// UpdateFugu brings the newest Fugu to a node in the background. FuguNode tells how it went.
func (o *Orchestrator) UpdateFugu(ctx context.Context, nodeID string) error {
	has, err := o.hasFugu(ctx, nodeID)
	if err != nil {
		return err
	}
	if !has {
		return ErrNoFugu
	}
	return o.updateAddon(&o.fuguSync(nodeID).addon, nodeID, fuguAddon(), func(ctx context.Context) error {
		if err := o.syncFugu(ctx, nodeID, true); err != nil {
			log.Printf("[orchestrator] could not bring Fugu on %s up to date: %v", nodeID, err)
		}
		return nil // FuguNode has the error already
	})
}

func takoProAddon() addonRequest { return addonRequest{Container: takoProName, Image: takoProImage()} }

// CheckTakoProUpdate looks for a newer Tako Pro in the background. TakoPro tells what it found.
func (o *Orchestrator) CheckTakoProUpdate(ctx context.Context) {
	if raw, err := o.setting(ctx, takoProKey); err != nil || raw == "" || o.takoPro.busy.Load() > 0 {
		return
	}
	o.checkAddon(&o.takoPro.addon, o.MasterNodeID(), takoProAddon())
}

// UpdateTakoPro brings the newest Tako Pro in the background. TakoPro tells how it went.
func (o *Orchestrator) UpdateTakoPro(ctx context.Context) error {
	raw, err := o.setting(ctx, takoProKey)
	if err != nil {
		return err
	}
	if raw == "" {
		return ErrNoTakoPro
	}
	return o.updateAddon(&o.takoPro.addon, o.MasterNodeID(), takoProAddon(), func(ctx context.Context) error {
		o.takoPro.mu.Lock()
		defer o.takoPro.mu.Unlock()
		token, err := o.takoProToken(ctx, false)
		if err != nil || token == "" { // removed meanwhile
			return err
		}
		return o.startTakoPro(ctx, token)
	})
}
