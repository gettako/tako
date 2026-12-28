package docker

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/mount"
)

// ComposeVolumesAction asks which volumes the containers of a stack mount. The stack is named by
// the container of the action.
const ComposeVolumesAction = "compose-volumes"

// volumeSizesTake is how long Docker may count: it reads through every volume of the node.
var volumeSizesTake = 15 * time.Second

// MountedVolume is a volume or a folder of the node that a container of a stack mounts.
type MountedVolume struct {
	Service string `json:"service"`
	Type    string `json:"type"` // volume or bind
	Name    string `json:"name"` // of a bind: the path on the node
	Target  string `json:"target"`
	// SizeBytes is missing for a bind, and when Docker could not tell.
	SizeBytes *int64 `json:"sizeBytes,omitempty"`
}

// ComposeVolumes lists what the containers of a stack mount, stopped ones included.
func (c *Client) ComposeVolumes(ctx context.Context, project string) ([]MountedVolume, error) {
	if c == nil || c.cli == nil {
		return nil, fmt.Errorf("docker client not available")
	}
	list, err := c.cli.ContainerList(ctx, container.ListOptions{
		All:     true,
		Filters: filters.NewArgs(filters.Arg("label", "com.docker.compose.project="+project)),
	})
	if err != nil {
		return nil, fmt.Errorf("could not list the containers of the stack: %w", err)
	}
	out := []MountedVolume{}
	sized := false
	for _, ctr := range list {
		if strings.EqualFold(ctr.Labels["com.docker.compose.oneoff"], "true") {
			continue
		}
		for _, m := range ctr.Mounts {
			v := MountedVolume{Service: ctr.Labels["com.docker.compose.service"], Type: string(m.Type), Name: m.Name, Target: m.Destination}
			switch m.Type {
			case mount.TypeVolume:
				sized = true
			case mount.TypeBind:
				v.Name = m.Source
			default:
				continue
			}
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b MountedVolume) int {
		return cmp.Or(cmp.Compare(a.Service, b.Service), cmp.Compare(a.Target, b.Target), cmp.Compare(a.Name, b.Name))
	})
	out = slices.Compact(out) // replicas
	if !sized {
		return out, nil
	}

	ctx, cancel := context.WithTimeout(ctx, volumeSizesTake)
	defer cancel()
	usage, err := c.cli.DiskUsage(ctx, types.DiskUsageOptions{Types: []types.DiskUsageObject{types.VolumeObject}})
	if err != nil {
		return out, nil // the names matter more, and a missing size shows as unknown
	}
	sizes := map[string]int64{}
	for _, v := range usage.Volumes {
		if v.UsageData != nil && v.UsageData.Size >= 0 {
			sizes[v.Name] = v.UsageData.Size
		}
	}
	for i, v := range out {
		if size, ok := sizes[v.Name]; ok && v.Type == string(mount.TypeVolume) {
			out[i].SizeBytes = &size
		}
	}
	return out, nil
}
