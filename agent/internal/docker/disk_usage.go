package docker

import (
	"context"
	"errors"
	"strconv"
	"strings"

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
	Logs       int64 `json:"logs"` // of the containers; -1 is unknown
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
	out.Logs = c.logBytes(ctx)
	return out, nil
}

// logBytes adds up the log files of all containers, which Docker does not tell the size of. They are
// in a folder of the host that only root can read.
func (c *Client) logBytes(ctx context.Context) int64 {
	info, err := c.cli.Info(ctx)
	if err != nil || info.DockerRootDir == "" {
		return -1
	}
	out, exit, err := c.RunHostHelperWait(ctx, "tako-log-size", logSizeScript("/host"+info.DockerRootDir))
	if err != nil || exit != 0 {
		return -1
	}
	size, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return -1
	}
	return size
}

func logSizeScript(root string) string {
	dir := "'" + strings.ReplaceAll(root, "'", `'\''`) + "/containers'"
	return "cd " + dir + ` && find . -name '*-json.log*' -exec stat -c %s {} + | awk '{ n += $1 } END { printf "%d\n", n }'`
}
