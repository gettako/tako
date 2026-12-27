package fugu

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/docker/docker/errdefs"
)

// ProActionPrefix identifies the ContainerAction that carries a ProRequest.
const ProActionPrefix = "fugu-pro:"

const (
	proName   = "tako-fugu-pro"
	proVolume = "tako-fugu-pro"
	proStart  = 30 * time.Second
	proMemory = 512 // MB
)

// ProRequest is what the master wants of Fugu Pro, a program beside the master that never sees a
// request to a service.
type ProRequest struct {
	Remove bool `json:"remove,omitempty"`
	// Purge also removes its statistics and the image.
	Purge bool   `json:"purge,omitempty"`
	Image string `json:"image"`
	// Token is what lets the master, and nothing else on the network, talk to it.
	Token string `json:"token,omitempty"`
}

// HandlePro carries out the action.
func (m *Manager) HandlePro(ctx context.Context, payload string) error {
	var req ProRequest
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return errors.New("invalid fugu pro payload")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.Remove {
		return m.removePro(ctx, req)
	}
	spec := container.Config{Image: req.Image, Env: []string{"FUGU_PRO_TOKEN=" + req.Token}}
	if _, err := m.ensure(ctx, proName, spec, proVolume+":/data", proMemory, nil); err != nil {
		return err
	}
	return m.wait(ctx, proName, proStart, func(ip string) error {
		return healthyAt("http://" + net.JoinHostPort(ip, "8490") + "/healthz")
	})
}

func (m *Manager) removePro(ctx context.Context, req ProRequest) error {
	if err := m.docker.ContainerStop(ctx, proName, container.StopOptions{}); err != nil && !client.IsErrNotFound(err) {
		return err
	}
	if err := m.docker.ContainerRemove(ctx, proName, container.RemoveOptions{Force: true}); err != nil && !client.IsErrNotFound(err) {
		return err
	}
	if !req.Purge {
		return nil
	}
	_, err := m.docker.ImageRemove(ctx, req.Image, image.RemoveOptions{PruneChildren: true})
	if err != nil && !client.IsErrNotFound(err) && !errdefs.IsConflict(err) {
		return err
	}
	if err := m.docker.VolumeRemove(ctx, proVolume, false); err != nil && !client.IsErrNotFound(err) {
		return err
	}
	return nil
}

func healthyAt(url string) error {
	res, err := (&http.Client{Timeout: time.Second}).Get(url)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return errors.New(res.Status)
	}
	return nil
}
