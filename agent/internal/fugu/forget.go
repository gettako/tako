package fugu

import (
	"context"
	"errors"
	"net/netip"

	"github.com/docker/docker/client"
)

// ForgetActionPrefix starts the action that deletes what CrowdSec noted about an address, which
// follows.
const ForgetActionPrefix = "fugu-forget:"

// Forget deletes the alerts of an address. Without an engine there are none.
func (m *Manager) Forget(ctx context.Context, address string) error {
	ip, err := netip.ParseAddr(address) // it goes into a shell command
	if err != nil || ip.Zone() != "" {
		return errors.New("not an IP address")
	}
	out, code, err := m.exec(ctx, engineName, "cscli alerts delete --ip "+ip.String())
	if client.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if code != 0 {
		return errors.New("CrowdSec: " + lastLines(out, 1))
	}
	return nil
}
