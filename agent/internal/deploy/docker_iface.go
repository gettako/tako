package deploy

import (
	"context"
	"io"

	"gettako.dev/tako/agent/internal/docker"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// dockerEngine is the minimal subset of Docker Engine operations used by Executor.
type dockerEngine interface {
	ListContainers(ctx context.Context, all bool) ([]types.Container, error)
	VolumeList(ctx context.Context, options volume.ListOptions) (volume.ListResponse, error)
	ImagePull(ctx context.Context, refStr string, options image.PullOptions) (io.ReadCloser, error)
	ImageInspectWithRaw(ctx context.Context, imageID string) (types.ImageInspect, []byte, error)
	ImageBuild(ctx context.Context, buildContext io.Reader, options types.ImageBuildOptions) (types.ImageBuildResponse, error)
	ContainerStop(ctx context.Context, containerID string, options container.StopOptions) error
	ContainerRemove(ctx context.Context, containerID string, options container.RemoveOptions) error
	ContainerCreate(ctx context.Context, config *container.Config, hostConfig *container.HostConfig, networkingConfig *network.NetworkingConfig, platform *ocispec.Platform, containerName string) (container.CreateResponse, error)
	ContainerStart(ctx context.Context, containerID string, options container.StartOptions) error
	ContainerInspect(ctx context.Context, containerID string) (types.ContainerJSON, error)
	NetworkConnect(ctx context.Context, networkID, containerID string, config *network.EndpointSettings) error
	ContainerLogs(ctx context.Context, containerID string, tailLines int) (string, error)
	ContainerStatPath(ctx context.Context, containerID, path string) (container.PathStat, error)
}

type dockerClientAdapter struct {
	cli *docker.Client
}

func (a *dockerClientAdapter) ListContainers(ctx context.Context, all bool) ([]types.Container, error) {
	return a.cli.ListContainers(ctx, all)
}

func (a *dockerClientAdapter) ContainerLogs(ctx context.Context, containerID string, tailLines int) (string, error) {
	return a.cli.ContainerLogs(ctx, containerID, tailLines)
}

func (a *dockerClientAdapter) ContainerStatPath(ctx context.Context, containerID, path string) (container.PathStat, error) {
	return a.cli.RawClient().ContainerStatPath(ctx, containerID, path)
}

func (a *dockerClientAdapter) ImagePull(ctx context.Context, refStr string, options image.PullOptions) (io.ReadCloser, error) {
	return a.cli.RawClient().ImagePull(ctx, refStr, options)
}

func (a *dockerClientAdapter) ImageInspectWithRaw(ctx context.Context, imageID string) (types.ImageInspect, []byte, error) {
	return a.cli.RawClient().ImageInspectWithRaw(ctx, imageID)
}

func (a *dockerClientAdapter) VolumeList(ctx context.Context, options volume.ListOptions) (volume.ListResponse, error) {
	return a.cli.RawClient().VolumeList(ctx, options)
}

func (a *dockerClientAdapter) ImageBuild(ctx context.Context, buildContext io.Reader, options types.ImageBuildOptions) (types.ImageBuildResponse, error) {
	return a.cli.RawClient().ImageBuild(ctx, buildContext, options)
}

func (a *dockerClientAdapter) NetworkConnect(ctx context.Context, networkID, containerID string, config *network.EndpointSettings) error {
	return a.cli.RawClient().NetworkConnect(ctx, networkID, containerID, config)
}

func (a *dockerClientAdapter) ContainerStop(ctx context.Context, containerID string, options container.StopOptions) error {
	return a.cli.RawClient().ContainerStop(ctx, containerID, options)
}

func (a *dockerClientAdapter) ContainerRemove(ctx context.Context, containerID string, options container.RemoveOptions) error {
	return a.cli.RawClient().ContainerRemove(ctx, containerID, options)
}

func (a *dockerClientAdapter) ContainerCreate(ctx context.Context, config *container.Config, hostConfig *container.HostConfig, networkingConfig *network.NetworkingConfig, platform *ocispec.Platform, containerName string) (container.CreateResponse, error) {
	return a.cli.RawClient().ContainerCreate(ctx, config, hostConfig, networkingConfig, platform, containerName)
}

func (a *dockerClientAdapter) ContainerStart(ctx context.Context, containerID string, options container.StartOptions) error {
	return a.cli.RawClient().ContainerStart(ctx, containerID, options)
}

func (a *dockerClientAdapter) ContainerInspect(ctx context.Context, containerID string) (types.ContainerJSON, error) {
	return a.cli.RawClient().ContainerInspect(ctx, containerID)
}
