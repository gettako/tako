package fugu

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/docker/docker/client"
)

const maxReleaseArchiveSize = 16 << 20

var (
	releaseVersionPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	releaseDigestPattern  = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type imageRelease struct {
	Version string                  `json:"version"`
	Assets  map[string]releaseAsset `json:"assets"`
}

type releaseAsset struct {
	SHA256  string `json:"sha256"`
	ImageID string `json:"imageId"`
}

func (m *Manager) loadRelease(ctx context.Context, httpClient *http.Client, ref string, release imageRelease) (string, error) {
	if !releaseVersionPattern.MatchString(release.Version) || ref != "tako-fugu:"+release.Version[1:] {
		return "", errors.New("invalid Fugu release version or image tag")
	}
	asset, ok := release.Assets[runtime.GOARCH]
	if !ok {
		return "", fmt.Errorf("Fugu %s has no release image for %s", release.Version, runtime.GOARCH)
	}
	imageDigest, hasPrefix := strings.CutPrefix(asset.ImageID, "sha256:")
	if !hasPrefix || !releaseDigestPattern.MatchString(imageDigest) || !releaseDigestPattern.MatchString(asset.SHA256) {
		return "", errors.New("invalid Fugu release archive digest or image ID")
	}
	if loaded, err := m.docker.ImageInspect(ctx, asset.ImageID); err == nil {
		if loaded.Os != "linux" || loaded.Architecture != runtime.GOARCH {
			return "", errors.New("pinned Fugu image does not match this node's platform")
		}
		return asset.ImageID, nil
	} else if !client.IsErrNotFound(err) {
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	archive := fmt.Sprintf("fugu-%s-linux-%s.tar.gz", release.Version, runtime.GOARCH)
	url := "https://github.com/gettako/fugu/releases/download/" + release.Version + "/" + archive
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download Fugu release archive: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseArchiveSize+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxReleaseArchiveSize {
		return "", errors.New("Fugu release archive is too large")
	}
	digest := sha256.Sum256(body)
	if hex.EncodeToString(digest[:]) != asset.SHA256 {
		return "", errors.New("Fugu release archive checksum does not match")
	}
	loaded, err := m.docker.ImageLoad(ctx, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer loaded.Body.Close()
	if err := streamError(loaded.Body); err != nil {
		return "", fmt.Errorf("load Fugu release image: %w", err)
	}
	inspected, err := m.docker.ImageInspect(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("inspect Fugu release image: %w", err)
	}
	if inspected.ID != asset.ImageID || inspected.Os != "linux" || inspected.Architecture != runtime.GOARCH {
		return "", errors.New("loaded Fugu image does not match the pinned image ID or platform")
	}
	return asset.ImageID, nil
}
