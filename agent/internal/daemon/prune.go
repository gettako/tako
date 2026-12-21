package daemon

import (
	"context"
	"encoding/json"
	"strings"
)

// PruneActionPrefix identifies a ContainerAction payload that cleans the node's disk. A bare "prune"
// means the defaults: dangling images and build cache.
const PruneActionPrefix = "prune"

type pruneOptions struct {
	BuildCache bool `json:"buildCache"`
	All        bool `json:"all"`
}

// runPrune prunes the disk and returns the JSON report for the master, or the reason it failed.
func (d *Daemon) runPrune(ctx context.Context, action string) (ok bool, msg string) {
	opts := pruneOptions{BuildCache: true}
	if raw := strings.TrimPrefix(action, PruneActionPrefix+":"); raw != action {
		if err := json.Unmarshal([]byte(raw), &opts); err != nil {
			return false, "invalid prune options: " + err.Error()
		}
	}
	res, err := d.dockerCli.Prune(ctx, opts.BuildCache, opts.All)
	if err != nil {
		return false, err.Error()
	}
	out, _ := json.Marshal(res)
	return true, string(out)
}
