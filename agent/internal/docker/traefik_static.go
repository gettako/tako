package docker

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/pkg/stdcopy"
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

// ReloadTraefik restarts Traefik so it reads traefik.yml again, and fails with what Traefik logged
// since when it does not keep running.
func (c *Client) ReloadTraefik(ctx context.Context) error {
	if c == nil || c.cli == nil {
		return errors.New("docker is not available on this node")
	}
	since := time.Now()
	if err := c.cli.ContainerRestart(ctx, "tako-traefik", container.StopOptions{}); err != nil {
		return fmt.Errorf("could not restart Traefik: %w", err)
	}
	restarted, err := c.cli.ContainerInspect(ctx, "tako-traefik")
	if err != nil {
		return fmt.Errorf("could not check Traefik after the restart: %w", err)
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
	if restarted.State != nil && traefikKeptRunning(restarted.State.StartedAt, after.State) {
		return nil
	}
	msg := "Traefik did not keep running after the restart, so sites on this node are down."
	if lines := c.traefikLinesSince(ctx, since); lines != "" {
		msg += " It said: " + lines
	}
	return errors.New(msg)
}

// traefikKeptRunning says whether Traefik still runs as the process the restart started: one that
// exited was started again by its restart policy, with another start time.
func traefikKeptRunning(startedAt string, now *container.State) bool {
	return now != nil && now.Running && !now.Restarting && now.StartedAt == startedAt
}

func (c *Client) traefikLinesSince(ctx context.Context, since time.Time) string {
	rc, err := c.cli.ContainerLogs(ctx, "tako-traefik", container.LogsOptions{
		ShowStdout: true, ShowStderr: true, Since: since.UTC().Format(time.RFC3339Nano), Tail: "20",
	})
	if err != nil {
		return ""
	}
	defer rc.Close()
	var out bytes.Buffer
	_, _ = stdcopy.StdCopy(&out, &out, io.LimitReader(rc, 64*1024))
	return lastTraefikLines(out.String())
}

// lastTraefikLines keeps what Traefik said once: one that cannot start says the same at every
// attempt, at another time.
func lastTraefikLines(logs string) string {
	seen := map[string]bool{}
	var lines []string
	for _, l := range strings.Split(logs, "\n") {
		l = traefikLogText(strings.TrimSpace(l))
		if l == "" || seen[l] {
			continue
		}
		seen[l] = true
		lines = append(lines, l)
	}
	if len(lines) > 5 {
		lines = lines[len(lines)-5:]
	}
	return strings.Join(lines, "\n")
}

// traefikLogText is the message and the error of a JSON log line, else the line itself.
func traefikLogText(line string) string {
	var entry struct {
		Message string `json:"message"`
		Msg     string `json:"msg"`
		Error   string `json:"error"`
	}
	if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &entry) != nil {
		return line
	}
	text := strings.TrimSpace(entry.Message + entry.Msg)
	switch {
	case text == "":
		text = entry.Error
	case entry.Error != "":
		text += ": " + entry.Error
	}
	if text == "" {
		return line
	}
	return text
}

// TraefikLog returns the end of Traefik's log of a bit more than a day, which is how often Traefik
// tries a renewal again. The number of lines is limited, as visits can be in the log too.
func (c *Client) TraefikLog(ctx context.Context) string {
	if c == nil || c.cli == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	rc, err := c.cli.ContainerLogs(ctx, "tako-traefik", container.LogsOptions{
		ShowStdout: true, ShowStderr: true, Since: time.Now().Add(-26 * time.Hour).UTC().Format(time.RFC3339), Tail: "20000",
	})
	if err != nil {
		return ""
	}
	defer rc.Close()
	var out bytes.Buffer
	_, _ = stdcopy.StdCopy(&out, &out, io.LimitReader(rc, 32<<20))
	return out.String()
}
