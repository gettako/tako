package docker

import (
	"context"
	"fmt"
	"strings"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
)

// ImageCheckActionPrefix starts a container action that compares a service's running image with
// its registry. The rest of the action is an ImageCheckRequest in JSON.
const ImageCheckActionPrefix = "image-check:"

// ImageCheckRequest names the service and the image reference it is configured with.
type ImageCheckRequest struct {
	ServiceID string `json:"serviceId"`
	Image     string `json:"image"`
	// RegistryAuth is the X-Registry-Auth value, empty for anonymous access.
	RegistryAuth string `json:"registryAuth,omitempty"`
}

// ImageCheckResult holds the digests compared. UpToDate is not RunningDigest == LatestDigest: an
// image pulled under several digests is current when any of them is the registry's.
type ImageCheckResult struct {
	RunningDigest string `json:"runningDigest"`
	LatestDigest  string `json:"latestDigest"`
	UpToDate      bool   `json:"upToDate"`
}

// CheckImageUpdate asks the registry for the digest the tag points to now and compares it with the
// image the service's container runs. It pulls nothing.
func (c *Client) CheckImageUpdate(ctx context.Context, req ImageCheckRequest) (ImageCheckResult, error) {
	var res ImageCheckResult
	if c == nil || c.cli == nil {
		return res, fmt.Errorf("docker client not available")
	}
	list, err := c.cli.ContainerList(ctx, container.ListOptions{
		All:     true,
		Filters: filters.NewArgs(filters.Arg("label", "tako.service.id="+req.ServiceID)),
	})
	if err != nil {
		return res, err
	}
	var imageID string
	var newest int64
	running := false
	for _, ctr := range list {
		up := ctr.State == "running"
		if imageID == "" || (up && !running) || (up == running && ctr.Created > newest) {
			imageID, newest, running = ctr.ImageID, ctr.Created, up
		}
	}
	if imageID == "" {
		return res, fmt.Errorf("the service has no container on this node, deploy it first")
	}

	img, _, err := c.cli.ImageInspectWithRaw(ctx, imageID)
	if err != nil {
		return res, fmt.Errorf("could not read the running image: %w", err)
	}
	if len(img.RepoDigests) == 0 {
		return res, fmt.Errorf("the running image has no registry digest, so it was not pulled from a registry")
	}

	dist, err := c.cli.DistributionInspect(ctx, req.Image, req.RegistryAuth)
	if err != nil {
		return res, err
	}
	res.LatestDigest = dist.Descriptor.Digest.String()
	for _, ref := range img.RepoDigests {
		_, digest, _ := strings.Cut(ref, "@")
		if res.RunningDigest == "" || digest == res.LatestDigest {
			res.RunningDigest = digest
		}
	}
	res.UpToDate = res.RunningDigest == res.LatestDigest
	return res, nil
}
