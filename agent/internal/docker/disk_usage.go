package docker

import (
	"context"
	"errors"

	"github.com/docker/docker/api/types"
)

// DiskUsageAction is the ContainerAction that measures what Docker keeps on the disk.
const DiskUsageAction = "disk-usage"

// DiskUsage is how many bytes Docker keeps on the disk, as `docker system df` counts them.
type DiskUsage struct {
	Images     int64 `json:"images"`
	Containers int64 `json:"containers"`
	Volumes    int64 `json:"volumes"`
	BuildCache int64 `json:"buildCache"`
	// Prunable is the part of the build cache that a prune can remove: images and builds need the rest.
	Prunable int64 `json:"prunable"`
}

// DiskUsage measures the disk. Docker walks through all volumes for it, so ask only when somebody looks.
func (c *Client) DiskUsage(ctx context.Context) (DiskUsage, error) {
	var out DiskUsage
	if c == nil || c.cli == nil {
		return out, errors.New("docker client not available")
	}
	usage, err := c.cli.DiskUsage(ctx, types.DiskUsageOptions{})
	if err != nil {
		return out, err
	}
	out.Images = usage.LayersSize
	for _, container := range usage.Containers {
		out.Containers += container.SizeRw
	}
	for _, v := range usage.Volumes {
		if v.UsageData != nil && v.UsageData.Size > 0 { // -1 is unknown
			out.Volumes += v.UsageData.Size
		}
	}
	for _, record := range usage.BuildCache {
		out.BuildCache += record.Size
		if !record.Shared && !record.InUse {
			out.Prunable += record.Size
		}
	}
	return out, nil
}
