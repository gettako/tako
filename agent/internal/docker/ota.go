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

// switchPrefix marks an update target that moves the node to another channel. Without it a node
// refuses an update meant for a channel it does not run.
const switchPrefix = "switch:"

// parseOTATarget splits an update target: a commit for a node that builds from source, or
// <release tag>@<commit> for a node that pulls release images, either one behind switchPrefix
// when it changes the node's channel.
func parseOTATarget(target string) (tag, commit string, switching bool, err error) {
	target, switching = strings.CutPrefix(target, switchPrefix)
	commit = target
	if i := strings.Index(target, "@"); i >= 0 {
		tag, commit = target[:i], target[i+1:]
		if !tagPattern.MatchString(tag) {
			return "", "", false, fmt.Errorf("invalid release tag %q", tag)
		}
	}
	if !commitPattern.MatchString(commit) {
		return "", "", false, fmt.Errorf("invalid commit %q", commit)
	}
	return tag, commit, switching, nil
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
	tag, commit, switching, err := parseOTATarget(target)
	if err != nil {
		return "", err
	}
	switchFlag := ""
	if switching {
		switchFlag = "1"
	}
	services := "agent"
	if master {
		services = "server console agent"
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(otaScript))
	return fmt.Sprintf(`sync; mkdir -p /host/opt/tako/update; echo %s | base64 -d >/host/opt/tako/update/ota.sh && chroot /host env TARGET=%s TAG=%s SWITCH=%s SERVICES="%s" STATUS_FILE=%s sh /opt/tako/update/ota.sh`,
		b64, commit, tag, switchFlag, services, OTAStatusFile(master)), nil
}

// OTAUpdate starts the gated, rollback-capable update of this node to target (see parseOTATarget).
func (c *Client) OTAUpdate(ctx context.Context, target string, master bool) error {
	cmd, err := otaCommand(target, master)
	if err != nil {
		return err
	}
	return c.RunHostHelper(ctx, "tako-ota-updater", cmd)
}

// preflightCommand checks the node for an update to channel: stable, nightly, or "" for the
// channel it runs.
func preflightCommand(channel string) (string, error) {
	if channel != "" && channel != "stable" && channel != "nightly" {
		return "", fmt.Errorf("invalid channel %q", channel)
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(preflightScript))
	return fmt.Sprintf(`mkdir -p /host/opt/tako/update; echo %s | base64 -d >/host/opt/tako/update/preflight.sh && chroot /host env WANT=%s sh /opt/tako/update/preflight.sh`, b64, channel), nil
}

// OTAPreflight checks this node can take an update to channel ("" for the one it runs). It
// returns "" when it can, else the reason.
func (c *Client) OTAPreflight(ctx context.Context, channel string) (string, error) {
	cmd, err := preflightCommand(channel)
	if err != nil {
		return "", err
	}
	out, exit, err := c.RunHostHelperWait(ctx, "tako-ota-preflight", cmd)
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

// protectComposeCommand makes the compose file of the installation, and the copy the updater keeps of it,
// readable for root only.
func protectComposeCommand(root string) string {
	return fmt.Sprintf(`for f in %[1]s/opt/tako/compose.yaml %[1]s/opt/tako/docker-compose.yml; do for f in "$f" "$f.rollback"; do [ ! -f "$f" ] || chmod 600 "$f"; done; done`, root)
}

// ProtectComposeFile runs that on the host. Installers up to v0.6 left secrets in the file for everybody
// to read. ota.sh does the same, but an update runs the script of the agent before it (#467).
func (c *Client) ProtectComposeFile(ctx context.Context) error {
	return c.RunHostHelper(ctx, "tako-protect-compose", protectComposeCommand("/host"))
}
