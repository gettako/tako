package deploy

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gettako.dev/tako/agent/internal/docker"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
)

// releasedContainer is a container as it was before releaseServiceHostPort took a host port from it.
type releasedContainer struct {
	id, name string
	inspect  types.ContainerJSON // empty when it was only stopped
}

// releaseServiceHostPort releases conflicting host port bindings for services that publish to host
// ports. It returns the containers it changed, for returnHostPorts when the deploy fails.
func (e *Executor) releaseServiceHostPort(
	ctx context.Context,
	serviceID string,
	serviceName string,
	currentContainerName string,
	targetPort int,
	sendLog func(step, msg string, isError bool),
) (released []releasedContainer) {
	if e.dockerCli == nil || targetPort <= 0 {
		return nil
	}
	// The container is removed before it is recreated: a cancel in between would lose it.
	ctx = context.WithoutCancel(ctx)

	runningContainers, err := e.dockerCli.ListContainers(ctx, false)
	if err != nil {
		return nil
	}

	prefix := fmt.Sprintf("/tako-app-%s-", serviceName)
	exactLegacy := fmt.Sprintf("/tako-app-%s", serviceName)

	for _, c := range runningContainers {
		// Skip container being currently created/deployed
		isCurrent := false
		for _, n := range c.Names {
			cleanN := strings.TrimPrefix(n, "/")
			if cleanN == currentContainerName {
				isCurrent = true
				break
			}
		}
		if isCurrent {
			continue
		}

		// Check if it belongs to this service
		isServiceContainer := false
		if c.Labels["tako.service.id"] == serviceID {
			isServiceContainer = true
		} else if !docker.OwnedByOther(c, serviceName) {
			for _, n := range c.Names {
				if strings.HasPrefix(n, prefix) || n == exactLegacy {
					isServiceContainer = true
					break
				}
			}
		}

		if !isServiceContainer {
			continue
		}

		// Check if it currently binds targetPort on the host
		hasPortBinding := false
		for _, p := range c.Ports {
			if p.PublicPort == uint16(targetPort) {
				hasPortBinding = true
				break
			}
		}

		if !hasPortBinding {
			continue
		}

		cName := ""
		if len(c.Names) > 0 {
			cName = strings.TrimPrefix(c.Names[0], "/")
		} else {
			cName = c.ID[:12]
		}

		inspect, inspectErr := e.dockerCli.ContainerInspect(ctx, c.ID)
		if inspectErr != nil {
			_ = e.dockerCli.ContainerStop(ctx, c.ID, container.StopOptions{})
			released = append(released, releasedContainer{id: c.ID, name: cName})
			sendLog("Deploy", fmt.Sprintf("Stopped conflicting container %s to release host port %d", cName, targetPort), false)
			continue
		}

		released = append(released, releasedContainer{id: c.ID, name: cName, inspect: inspect})

		// Stop and remove container currently holding the host port
		_ = e.dockerCli.ContainerStop(ctx, c.ID, container.StopOptions{})
		_ = e.dockerCli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true})

		// Recreate the container without this host port so it remains alive on Traefik network
		cfg := inspect.Config
		if cfg != nil {
			cfg.Hostname = ""
			if inspect.Image != "" {
				cfg.Image = inspect.Image
			}
		}
		recreated, createErr := e.dockerCli.ContainerCreate(
			ctx,
			cfg,
			hostConfigWithoutPort(inspect, targetPort),
			&network.NetworkingConfig{
				EndpointsConfig: map[string]*network.EndpointSettings{
					"tako-network": {},
				},
			},
			nil,
			cName,
		)
		if createErr == nil {
			_ = e.dockerCli.ContainerStart(ctx, recreated.ID, container.StartOptions{})
			sendLog("Deploy", fmt.Sprintf("Released host port %d from preview container %s (kept active on Traefik network)", targetPort, cName), false)
		} else {
			sendLog("Deploy", fmt.Sprintf("Released host port %d by stopping preview container %s", targetPort, cName), false)
		}
	}
	return released
}

// returnHostPorts puts the containers back as they were before a failed deploy took their host ports.
func (e *Executor) returnHostPorts(released []releasedContainer, sendLog func(step, msg string, isError bool)) {
	done := map[string]bool{}
	for _, r := range released {
		// Every port taken from a container adds an entry. Only the first one has all its ports.
		if done[r.name] {
			continue
		}
		done[r.name] = true
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := e.returnHostPortsTo(ctx, r); err != nil {
			sendLog("Deploy", fmt.Sprintf("Error: container %s did not get its host ports back: %v", r.name, err), true)
		} else {
			sendLog("Deploy", fmt.Sprintf("Container %s has its host ports back", r.name), false)
		}
		cancel()
	}
}

func (e *Executor) returnHostPortsTo(ctx context.Context, r releasedContainer) error {
	id := r.id
	if r.inspect.ContainerJSONBase != nil {
		_ = e.dockerCli.ContainerStop(ctx, r.name, container.StopOptions{})
		_ = e.dockerCli.ContainerRemove(ctx, r.name, container.RemoveOptions{Force: true})
		created, err := e.dockerCli.ContainerCreate(ctx, r.inspect.Config, hostConfigWithoutPort(r.inspect, 0),
			&network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{"tako-network": {}}}, nil, r.name)
		if err != nil {
			return err
		}
		id = created.ID
	}
	return e.dockerCli.ContainerStart(ctx, id, container.StartOptions{})
}

// hostConfigWithoutPort returns the container's own host config, volumes and limits included, minus
// its bindings to hostPort. Port 0 keeps them all.
func hostConfigWithoutPort(inspect types.ContainerJSON, hostPort int) *container.HostConfig {
	if inspect.ContainerJSONBase == nil || inspect.HostConfig == nil {
		return &container.HostConfig{RestartPolicy: container.RestartPolicy{Name: "unless-stopped"}}
	}
	cfg := *inspect.HostConfig
	cfg.PortBindings = nat.PortMap{}
	for port, bindings := range inspect.HostConfig.PortBindings {
		for _, b := range bindings {
			if b.HostPort != strconv.Itoa(hostPort) {
				cfg.PortBindings[port] = append(cfg.PortBindings[port], b)
			}
		}
	}

	// Volumes the image declares are only in Mounts; without a bind the new container gets empty ones.
	configured := map[string]bool{}
	for _, b := range cfg.Binds {
		if parts := strings.Split(b, ":"); len(parts) > 1 {
			configured[parts[1]] = true
		}
	}
	for _, m := range cfg.Mounts {
		configured[m.Target] = true
	}
	cfg.Binds = slices.Clone(cfg.Binds)
	for _, m := range inspect.Mounts {
		if m.Type == mount.TypeVolume && m.Name != "" && !configured[m.Destination] {
			cfg.Binds = append(cfg.Binds, m.Name+":"+m.Destination)
		}
	}
	return &cfg
}
