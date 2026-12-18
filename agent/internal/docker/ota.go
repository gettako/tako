package docker

import (
	"context"
	_ "embed"
	"encoding/base64"
	"fmt"
	"regexp"
)

//go:embed ota.sh
var otaScript string

var commitPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// OTAStatusFile is where the updater on this node reports progress. On the master it sits in the
// server's data directory so the restarted server can read how its own update ended.
func OTAStatusFile(master bool) string {
	if master {
		return "/opt/tako/data/sqlite/ota-status.json"
	}
	return "/opt/tako/update/status.json"
}

// otaCommand builds the helper's shell command: it drops the script on the host and runs it there,
// so quoting of the script never matters. The master updates server and console before its own
// agent, which is last because it is the one that has to reach the new server.
func otaCommand(commit string, master bool) (string, error) {
	if !commitPattern.MatchString(commit) {
		return "", fmt.Errorf("invalid commit %q", commit)
	}
	services := "agent"
	if master {
		services = "server console agent"
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(otaScript))
	return fmt.Sprintf(`sync; mkdir -p /host/opt/tako/update; echo %s | base64 -d >/host/opt/tako/update/ota.sh && chroot /host env TARGET=%s SERVICES="%s" STATUS_FILE=%s sh /opt/tako/update/ota.sh`,
		b64, commit, services, OTAStatusFile(master)), nil
}

// OTAUpdate starts the gated, rollback-capable update of this node to commit.
func (c *Client) OTAUpdate(ctx context.Context, commit string, master bool) error {
	cmd, err := otaCommand(commit, master)
	if err != nil {
		return err
	}
	return c.RunHostHelper(ctx, "tako-ota-updater", cmd)
}
