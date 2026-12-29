package fugu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gettako.dev/tako/agent/internal/buildinfo"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/client"
)

// revisionLabel names the commit an image was built from.
const revisionLabel = "org.opencontainers.image.revision"

const (
	buildLimit = 30 * time.Minute
	buildAgain = time.Hour // after a build that failed
)

func (m *Manager) image(ctx context.Context, req Request) (string, error) {
	if req.Release != nil {
		if req.Source != "" {
			return "", errors.New("Fugu release and source cannot be used together")
		}
		return m.loadRelease(ctx, http.DefaultClient, req.Image, *req.Release)
	}
	if req.Source == "" {
		return req.Image, m.pull(ctx, req.Image)
	}
	if _, err := m.docker.ImageInspect(ctx, req.Image); err == nil || !client.IsErrNotFound(err) {
		return req.Image, err
	}
	return req.Image, m.build(ctx, req)
}

// build builds the newest commit of main, unless the image is from that commit already.
func (m *Manager) build(ctx context.Context, req Request) error {
	dir, err := os.MkdirTemp("", "tako-fugu-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if _, err := git(ctx, "clone", "--quiet", "--bare", "--depth", "1", "--branch", "main", "--", req.Source, dir); err != nil {
		return fmt.Errorf("could not download the source: %w", err)
	}
	head, err := git(ctx, "-C", dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	commit := strings.TrimSpace(string(head))
	old, err := m.docker.ImageInspect(ctx, req.Image)
	if err != nil && !client.IsErrNotFound(err) {
		return err
	}
	if err != nil || old.Config == nil || old.Config.Labels[revisionLabel] != commit {
		source, err := git(ctx, "-C", dir, "archive", "--format=tar", "HEAD")
		if err != nil {
			return err
		}
		res, err := m.docker.ImageBuild(ctx, bytes.NewReader(source), types.ImageBuildOptions{
			Tags:        []string{req.Image},
			Labels:      map[string]string{revisionLabel: commit},
			Remove:      true,
			ForceRemove: true,
			CPUShares:   256, // a quarter of the usual, so the services come first
		})
		if err != nil {
			return fmt.Errorf("could not build it: %w", err)
		}
		defer func() { _ = res.Body.Close() }()
		if err := streamError(res.Body); err != nil {
			return fmt.Errorf("could not build it: %w", err)
		}
	}
	return writeFile(m.builtPath(), []byte(buildinfo.Commit))
}

// builtPath holds the commit of the agent that last built Fugu.
func (m *Manager) builtPath() string { return filepath.Join(m.stateDir, "built") }

// Update builds Fugu again after an update of Tako. The old one runs until the new one is ready, and
// stays when the build fails.
func (m *Manager) Update(ctx context.Context) error {
	m.mu.Lock()
	req, ok, err := m.last()
	m.mu.Unlock()
	if err != nil || !ok || req.Source == "" || time.Since(m.buildTried) < buildAgain {
		return err
	}
	built, err := os.ReadFile(m.builtPath())
	if err == nil && string(built) == buildinfo.Commit {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	m.buildTried = time.Now()
	limited, cancel := context.WithTimeout(ctx, buildLimit)
	defer cancel()
	if err := m.build(limited, req); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if req, ok, err = m.last(); err != nil || !ok || req.Source == "" {
		return err // it was removed or changed meanwhile
	}
	_, err = m.apply(ctx, req)
	return err
}

func git(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git: %w: %s", err, strings.TrimSpace(problem.String()))
	}
	return out.Bytes(), nil
}
