package docker

import (
	"context"
	"fmt"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
)

// PruneResult is what a disk prune actually removed.
type PruneResult struct {
	ImagesDeleted          int    `json:"imagesDeleted"`
	ImagesBytes            uint64 `json:"imagesBytes"`
	BuildCacheDeleted      int    `json:"buildCacheDeleted"`
	BuildCacheDeletedBytes uint64 `json:"buildCacheDeletedBytes"`
	SpaceReclaimedBytes    uint64 `json:"spaceReclaimedBytes"`
}

// danglingImages selects untagged images. Docker still keeps any of them that a container, running
// or stopped, was created from, so a service's own images are never removed.
func danglingImages() filters.Args {
	return filters.NewArgs(filters.Arg("dangling", "true"))
}

// Prune removes dangling images and, when buildCache is set, build cache that no build is using
// (all=true also drops cache that is only unused, not dangling). It never touches containers,
// tagged images or volumes: Tako's data lives in volumes.
func (c *Client) Prune(ctx context.Context, buildCache, all bool) (PruneResult, error) {
	var res PruneResult
	if c == nil || c.cli == nil {
		return res, fmt.Errorf("docker client not available")
	}
	imgs, err := c.cli.ImagesPrune(ctx, danglingImages())
	if err != nil {
		return res, fmt.Errorf("could not prune images: %w", err)
	}
	res.ImagesDeleted = len(imgs.ImagesDeleted)
	res.ImagesBytes = imgs.SpaceReclaimed
	if buildCache {
		cache, err := c.cli.BuildCachePrune(ctx, types.BuildCachePruneOptions{All: all})
		if err != nil {
			res.SpaceReclaimedBytes = res.ImagesBytes
			return res, fmt.Errorf("pruned %d images but not the build cache: %w", res.ImagesDeleted, err)
		}
		res.BuildCacheDeleted = len(cache.CachesDeleted)
		res.BuildCacheDeletedBytes = cache.SpaceReclaimed
	}
	res.SpaceReclaimedBytes = res.ImagesBytes + res.BuildCacheDeletedBytes
	return res, nil
}
