package deploy

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/volume"
	"gopkg.in/yaml.v3"
)

const composeVolumeLabel = "com.docker.compose.volume"

// projectVolumes returns the volumes of a compose file that Compose names after the project.
func projectVolumes(content []byte) ([]string, error) {
	var file struct {
		Volumes map[string]struct {
			Name     string `yaml:"name"`
			External any    `yaml:"external"`
		} `yaml:"volumes"`
	}
	if err := yaml.Unmarshal(content, &file); err != nil {
		return nil, fmt.Errorf("reading the volumes of the compose file failed: %w", err)
	}
	var out []string
	for key, v := range file.Volumes {
		if v.Name == "" && (v.External == nil || v.External == false) {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return out, nil
}

// checkFreshVolumes refuses a deploy that would start a stack on a new, empty volume while the node
// holds a volume of that name from another stack that nothing uses: after a service is split or
// created again, that is where its data is.
func (e *Executor) checkFreshVolumes(ctx context.Context, projectName string, content []byte, sendLog func(step, msg string, isError bool)) error {
	keys, err := projectVolumes(content)
	if err != nil || len(keys) == 0 || e.dockerCli == nil {
		return err
	}
	list, err := e.dockerCli.VolumeList(ctx, volume.ListOptions{Filters: filters.NewArgs(filters.Arg("label", composeVolumeLabel))})
	if err != nil {
		return fmt.Errorf("listing the volumes of the node failed: %w", err)
	}
	running, err := e.dockerCli.ListContainers(ctx, false)
	if err != nil {
		return fmt.Errorf("listing the containers of the node failed: %w", err)
	}
	inUse := map[string]bool{}
	for _, c := range running {
		for _, m := range c.Mounts {
			inUse[m.Name] = true
		}
	}
	for _, key := range keys {
		fresh := projectName + "_" + key
		var used, idle []string
		exists := false
		for _, v := range list.Volumes {
			switch {
			case v.Labels[composeVolumeLabel] != key:
			case v.Name == fresh:
				exists = true
			case inUse[v.Name]:
				used = append(used, v.Name)
			default:
				idle = append(idle, v.Name)
			}
		}
		if exists {
			continue
		}
		if len(idle) > 0 {
			msg := fmt.Sprintf("Stopped before starting %s on a new, empty volume: this node already has a volume %s from another stack (%s). To use its data, set \"name: %s\" and \"external: true\" for %s under volumes in the compose file. To start empty, set \"name: %s\" there.",
				projectName, key, strings.Join(idle, ", "), idle[0], key, fresh)
			sendLog("Deploy", msg, true)
			return fmt.Errorf("%s", msg)
		}
		if len(used) > 0 {
			sendLog("Deploy", fmt.Sprintf("Warning: %s starts on a new, empty volume %s. Another running stack has its own %s volume (%s), which stays as it is.", projectName, fresh, key, strings.Join(used, ", ")), false)
		}
	}
	return nil
}

// volumesLeftBy names the volumes only mounted by the given services of a project.
func (e *Executor) volumesLeftBy(ctx context.Context, projectName string, services []string) ([]string, error) {
	if e.dockerCli == nil {
		return nil, nil
	}
	all, err := e.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("listing the containers of the node failed: %w", err)
	}
	var left, kept []string
	for _, c := range all {
		gone := c.Labels["com.docker.compose.project"] == projectName && slices.Contains(services, c.Labels["com.docker.compose.service"])
		for _, m := range c.Mounts {
			if m.Type != mount.TypeVolume {
				continue
			}
			if gone {
				left = append(left, m.Name)
			} else {
				kept = append(kept, m.Name)
			}
		}
	}
	left = slices.DeleteFunc(left, func(name string) bool { return slices.Contains(kept, name) })
	slices.Sort(left)
	return slices.Compact(left), nil
}
