package docker

import (
	"context"
	_ "embed"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
)

//go:embed ota.sh
var otaScript string

//go:embed preflight.sh
var preflightScript string

var commitPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
var tagPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// parseOTATarget splits an update target: a commit for a node that builds from source, or
// <release tag>@<commit> for a node that pulls release images.
func parseOTATarget(target string) (tag, commit string, err error) {
	commit = target
	if i := strings.Index(target, "@"); i >= 0 {
		tag, commit = target[:i], target[i+1:]
		if !tagPattern.MatchString(tag) {
			return "", "", fmt.Errorf("invalid release tag %q", tag)
		}
	}
	if !commitPattern.MatchString(commit) {
		return "", "", fmt.Errorf("invalid commit %q", commit)
	}
	return tag, commit, nil
}

// OTAStatusFile is where the updater on this node reports progress. On the master it sits in the
// server's data directory so the restarted server can read how its own update ended.
func OTAStatusFile(master bool) string {
	if master {
		return "/opt/tako/data/sqlite/ota-status.json"
	}
	return "/opt/tako/data/agent/ota-status.json" // the agent reads it back through its /data mount
}

// otaCommand builds the helper's shell command: it drops the script on the host and runs it there,
// so quoting of the script never matters. The master updates server and console before its own
// agent, which is last because it is the one that has to reach the new server.
func otaCommand(target string, master bool) (string, error) {
	tag, commit, err := parseOTATarget(target)
	if err != nil {
		return "", err
	}
	services := "agent"
	if master {
		services = "server console agent"
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(otaScript))
	return fmt.Sprintf(`sync; mkdir -p /host/opt/tako/update; echo %s | base64 -d >/host/opt/tako/update/ota.sh && chroot /host env TARGET=%s TAG=%s SERVICES="%s" STATUS_FILE=%s sh /opt/tako/update/ota.sh`,
		b64, commit, tag, services, OTAStatusFile(master)), nil
}

// OTAUpdate starts the gated, rollback-capable update of this node to target (see parseOTATarget).
func (c *Client) OTAUpdate(ctx context.Context, target string, master bool) error {
	cmd, err := otaCommand(target, master)
	if err != nil {
		return err
	}
	return c.RunHostHelper(ctx, "tako-ota-updater", cmd)
}

func preflightCommand() string {
	b64 := base64.StdEncoding.EncodeToString([]byte(preflightScript))
	return fmt.Sprintf(`mkdir -p /host/opt/tako/update; echo %s | base64 -d >/host/opt/tako/update/preflight.sh && chroot /host sh /opt/tako/update/preflight.sh`, b64)
}

// OTAPreflight checks this node can take an update. It returns "" when it can, else the reason.
func (c *Client) OTAPreflight(ctx context.Context) (string, error) {
	out, exit, err := c.RunHostHelperWait(ctx, "tako-ota-preflight", preflightCommand())
	if err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	if exit == 0 && out == "ok" {
		return "", nil
	}
	if out == "" {
		out = fmt.Sprintf("the check exited with status %d without saying why", exit)
	}
	return out, nil
}
