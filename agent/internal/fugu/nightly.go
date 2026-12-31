package fugu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gettako.dev/tako/agent/internal/buildinfo"
	"github.com/docker/docker/client"
)

const (
	updateLimit = 30 * time.Minute
	updateAgain = time.Hour // after a download that failed
)

// isNightly says whether the tag moves to the newest commit. An image without a repository was
// built here by an agent from before 2027 and cannot be downloaded.
func isNightly(ref string) bool {
	return strings.HasSuffix(ref, ":nightly") && strings.Contains(ref, "/")
}

// updatedPath holds the commit of the agent that last looked for a newer Fugu.
func (m *Manager) updatedPath() string { return filepath.Join(m.stateDir, "built") }

// Update gets the newest nightly of Fugu after an update of Tako. The old one runs until the new one
// is here, and stays when the download fails. Without a new one nothing is touched.
func (m *Manager) Update(ctx context.Context) error {
	m.mu.Lock()
	req, ok, err := m.last()
	m.mu.Unlock()
	if err != nil || !ok || !isNightly(req.Image) || time.Since(m.updateTried) < updateAgain {
		return err
	}
	updated, err := os.ReadFile(m.updatedPath())
	if err == nil && string(updated) == buildinfo.Commit {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	m.updateTried = time.Now()
	limited, cancel := context.WithTimeout(ctx, updateLimit)
	defer cancel()
	old, err := m.docker.ImageInspect(limited, req.Image)
	if err != nil && !client.IsErrNotFound(err) {
		return err
	}
	if err := m.download(limited, req.Image); err != nil {
		return err
	}
	now, err := m.docker.ImageInspect(limited, req.Image)
	if err != nil {
		return err
	}
	if now.ID != old.ID {
		if err := m.applyLast(ctx); err != nil {
			return err
		}
	}
	return writeFile(m.updatedPath(), []byte(buildinfo.Commit))
}

// applyLast runs what the master asked for last. It may have removed Fugu during the download.
func (m *Manager) applyLast(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	req, ok, err := m.last()
	if err != nil || !ok {
		return err
	}
	_, err = m.apply(ctx, req)
	return err
}
