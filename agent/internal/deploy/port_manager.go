package deploy

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gettako.dev/tako/agent/internal/docker"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
)

// releaseServiceHostPort releases conflicting host port bindings for services that publish to host ports.
func (e *Executor) releaseServiceHostPort(
	ctx context.Context,
	serviceID string,
	serviceName string,
	currentContainerName string,
	targetPort int,
	sendLog func(step, msg string, isError bool),
) {
	if e.dockerCli == nil || targetPort <= 0 {
		return
	}
	// The container is removed before it is recreated: a cancel in between would lose it.
	ctx = context.WithoutCancel(ctx)

	runningContainers, err := e.dockerCli.ListContainers(ctx, false)
	if err != nil {
		return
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
			sendLog("Deploy", fmt.Sprintf("Stopped conflicting container %s to release host port %d", cName, targetPort), false)
			continue
		}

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
}

// hostConfigWithoutPort returns the container's own host config, volumes and limits included, minus
// its bindings to hostPort.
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
