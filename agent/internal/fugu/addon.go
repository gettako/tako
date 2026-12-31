package fugu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/docker/docker/client"
)

// AddonActionPrefix identifies the ContainerAction that carries an AddonRequest.
const AddonActionPrefix = "addon:"

// AddonRequest asks about the image of Fugu or Tako Pro. With Download the node gets the newest one
// instead, and the container that runs is left alone.
type AddonRequest struct {
	Container string `json:"container"`
	Image     string `json:"image"`
	Download  bool   `json:"download,omitempty"`
}

// AddonResult says what runs and whether the registry has something else under the tag.
type AddonResult struct {
	Build  string `json:"build"` // the commit it was built from, empty when the image does not say
	Newest bool   `json:"newest"`
}

// HandleAddon carries out the action and returns an AddonResult, or nothing after a download.
func (m *Manager) HandleAddon(ctx context.Context, payload string) (string, error) {
	var req AddonRequest
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return "", errors.New("invalid addon payload")
	}
	if req.Container != proxyName && req.Container != proName {
		return "", fmt.Errorf("%q is no addon", req.Container)
	}
	if req.Download {
		return "", m.download(ctx, req.Image)
	}
	running, err := m.docker.ContainerInspect(ctx, req.Container)
	if client.IsErrNotFound(err) {
		return "", errors.New("it does not run on this node")
	}
	if err != nil {
		return "", err
	}
	img, err := m.docker.ImageInspect(ctx, running.Image)
	if err != nil {
		return "", fmt.Errorf("could not read the running image: %w", err)
	}
	latest, err := m.docker.DistributionInspect(ctx, req.Image, "")
	if err != nil {
		return "", err
	}
	digest := "@" + latest.Descriptor.Digest.String()
	res := AddonResult{Newest: slices.ContainsFunc(img.RepoDigests, func(ref string) bool { return strings.HasSuffix(ref, digest) })}
	if img.Config != nil {
		res.Build = img.Config.Labels["org.opencontainers.image.revision"]
	}
	out, err := json.Marshal(res)
	return string(out), err
}
