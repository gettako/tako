package docker

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
)

// TraefikStaticFileLimit is the largest traefik.yml the agent writes. The content reaches the host in
// the command of a helper container, and one argument of a command holds at most 128 KiB.
const TraefikStaticFileLimit = 64 * 1024

// traefikSettle is how long a restarted Traefik must keep running to count as started. One that
// refuses its configuration exits within a second or two.
var traefikSettle = 5 * time.Second

var hostPathChars = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)

func safeHostPath(p string) bool {
	return hostPathChars.MatchString(p) && !strings.Contains(p, "..")
}

// traefikStaticSource is the file on the host that Traefik reads as /etc/traefik/traefik.yml.
func (c *Client) traefikStaticSource(ctx context.Context) (string, error) {
	info, err := c.cli.ContainerInspect(ctx, "tako-traefik")
	if err != nil {
		return "", fmt.Errorf("could not find Traefik on this node: %w", err)
	}
	for _, m := range info.Mounts {
		if m.Destination != "/etc/traefik/traefik.yml" {
			continue
		}
		if m.Type != "bind" || !safeHostPath(m.Source) {
			return "", fmt.Errorf("traefik.yml of this node is not a plain file on the host (%s)", m.Source)
		}
		return m.Source, nil
	}
	return "", errors.New("Traefik on this node does not read traefik.yml from the host")
}

// writeTraefikStaticCommand writes content over the file at source below root. It writes in place:
// Traefik mounts the file itself, and would not see a new file put in its place until recreated.
// The file stays as it was when the content cannot be decoded.
func writeTraefikStaticCommand(root, source string, content []byte) string {
	file := root + source
	tmp := file + ".tako-new"
	return fmt.Sprintf(`set -e; echo %s | base64 -d >'%s'; cat '%s' >'%s'; rm -f '%s'`,
		base64.StdEncoding.EncodeToString(content), tmp, tmp, file, tmp)
}

// WriteTraefikStatic replaces traefik.yml of this node. Traefik reads it when it starts again.
func (c *Client) WriteTraefikStatic(ctx context.Context, content []byte) error {
	if c == nil || c.cli == nil {
		return errors.New("docker is not available on this node")
	}
	if len(content) > TraefikStaticFileLimit {
		return fmt.Errorf("traefik.yml is larger than %d KB", TraefikStaticFileLimit/1024)
	}
	source, err := c.traefikStaticSource(ctx)
	if err != nil {
		return err
	}
	out, exit, err := c.RunHostHelperWait(ctx, "tako-traefik-static", writeTraefikStaticCommand("/host", source, content))
	if err != nil {
		return fmt.Errorf("could not write traefik.yml: %w", err)
	}
	if exit != 0 {
		return fmt.Errorf("could not write traefik.yml: %s", strings.TrimSpace(out))
	}
	return nil
}

// ReloadTraefik restarts Traefik so it reads traefik.yml again, and fails with the last lines of its
// log when it does not keep running.
func (c *Client) ReloadTraefik(ctx context.Context) error {
	if c == nil || c.cli == nil {
		return errors.New("docker is not available on this node")
	}
	before, err := c.cli.ContainerInspect(ctx, "tako-traefik")
	if err != nil {
		return fmt.Errorf("could not find Traefik on this node: %w", err)
	}
	if err := c.cli.ContainerRestart(ctx, "tako-traefik", container.StopOptions{}); err != nil {
		return fmt.Errorf("could not restart Traefik: %w", err)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(traefikSettle):
	}
	after, err := c.cli.ContainerInspect(ctx, "tako-traefik")
	if err != nil {
		return fmt.Errorf("could not check Traefik after the restart: %w", err)
	}
	if after.State != nil && after.State.Running && !after.State.Restarting && after.RestartCount == before.RestartCount {
		return nil
	}
	logs, _ := c.ContainerLogs(ctx, "tako-traefik", 5)
	return fmt.Errorf("Traefik did not keep running after the restart, so sites on this node are down. Its last lines: %s", strings.TrimSpace(logs))
}
