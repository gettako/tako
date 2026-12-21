package docker

import (
	"context"
	"fmt"

	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
)

// diskPruner is the part of the Docker client a disk prune needs.
type diskPruner interface {
	ImagesPrune(ctx context.Context, pruneFilters filters.Args) (image.PruneReport, error)
	BuildCachePrune(ctx context.Context, opts build.CachePruneOptions) (*build.CachePruneReport, error)
}

// PruneDisk removes dangling images and, when buildCache is set, unused build cache, and reports
// what it removed. It never touches volumes, and Docker keeps any image that a container (running
// or stopped) still uses, so images of Tako services stay.
func (c *Client) PruneDisk(ctx context.Context, buildCache bool) (string, error) {
	if c == nil || c.cli == nil {
		return "", fmt.Errorf("docker client not available")
	}
	return pruneDisk(ctx, c.cli, buildCache)
}

func pruneDisk(ctx context.Context, p diskPruner, buildCache bool) (string, error) {
	images, err := p.ImagesPrune(ctx, filters.NewArgs(filters.Arg("dangling", "true")))
	if err != nil {
		return "", fmt.Errorf("remove dangling images: %w", err)
	}
	removed := len(images.ImagesDeleted)
	reclaimed := images.SpaceReclaimed
	msg := fmt.Sprintf("removed %d dangling images", removed)

	if buildCache {
		report, err := p.BuildCachePrune(ctx, build.CachePruneOptions{})
		if err != nil {
			return "", fmt.Errorf("%s, then the build cache prune failed: %w", msg, err)
		}
		reclaimed += report.SpaceReclaimed
		msg += fmt.Sprintf(" and %d build cache records", len(report.CachesDeleted))
	}
	return fmt.Sprintf("%s, reclaimed %.1f MB", msg, float64(reclaimed)/(1024*1024)), nil
}
