package fugu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
)

const (
	rulesEvery = 24 * time.Hour
	rulesRetry = time.Hour
)

// Rules says how the last look for new detection rules went.
type Rules struct {
	// Engine is the container that has them. A new one starts with those of its image.
	Engine string `json:"engine"`
	// CheckedAt is the last time it worked.
	CheckedAt time.Time `json:"checkedAt"`
	TriedAt   time.Time `json:"triedAt"`
	Error     string    `json:"error,omitempty"`
}

func (r Rules) due(engine string, now time.Time) bool {
	if r.Engine != engine {
		return true
	}
	return now.Sub(r.CheckedAt) >= rulesEvery && now.Sub(r.TriedAt) >= rulesRetry
}

func (m *Manager) rulesPath() string { return filepath.Join(m.stateDir, "rules.json") }

// Rules is empty until the first look.
func (m *Manager) Rules() Rules {
	if r := m.rules.Load(); r != nil {
		return *r
	}
	var r Rules
	if raw, err := os.ReadFile(m.rulesPath()); err == nil {
		_ = json.Unmarshal(raw, &r)
	}
	m.rules.Store(&r)
	return r
}

// updateRules tries the new rules while the engine still runs with the old ones, and puts those
// back when they do not load.
const updateRules = `cp -a /etc/crowdsec /tmp/fugu-rules || exit 1
undo() { rm -rf /etc/crowdsec/*; cp -a /tmp/fugu-rules/. /etc/crowdsec/; rm -rf /tmp/fugu-rules; exit 1; }
cscli hub update && cscli hub upgrade || undo
crowdsec -t >/tmp/fugu-check 2>&1 || { echo "the new rules do not load:"; tail -n 1 /tmp/fugu-check; undo; }
rm -rf /tmp/fugu-rules`

// UpdateRules looks for new rules once a day. Requests pass unchecked for the seconds the engine
// takes to restart, so it only does when there is something new.
func (m *Manager) UpdateRules(ctx context.Context, exec func(ctx context.Context, name, cmd string) (string, int, error)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	req, installed, err := m.last()
	if err != nil || !installed {
		return err
	}
	info, err := m.docker.ContainerInspect(ctx, engineName)
	if client.IsErrNotFound(err) || err == nil && !info.State.Running {
		return nil
	}
	if err != nil {
		return err
	}
	state := m.Rules()
	if !state.due(info.ID, time.Now()) {
		return nil
	}
	if state.Engine != info.ID {
		state = Rules{Engine: info.ID}
	}
	state.TriedAt, state.Error = time.Now().UTC(), ""
	if err = m.tryRules(ctx, exec, req.Strict); err != nil {
		state.Error = err.Error()
	} else {
		state.CheckedAt = state.TriedAt
	}
	m.rules.Store(&state)
	raw, marshalErr := json.Marshal(state)
	if marshalErr != nil {
		return errors.Join(err, marshalErr)
	}
	return errors.Join(err, writeFile(m.rulesPath(), raw))
}

func (m *Manager) tryRules(ctx context.Context, exec func(ctx context.Context, name, cmd string) (string, int, error), strict bool) error {
	out, code, err := exec(ctx, engineName, updateRules)
	if err != nil {
		return err
	}
	if code != 0 {
		return errors.New(lastLines(out, 2))
	}
	if !strings.Contains(out, "downloading ") {
		return nil
	}
	if err := m.docker.ContainerRestart(ctx, engineName, container.StopOptions{}); err != nil {
		return err
	}
	if err := m.engineReady(ctx, strict); err != nil {
		return fmt.Errorf("CrowdSec did not come back with the new rules: %w", err)
	}
	return nil
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], " ")
}
