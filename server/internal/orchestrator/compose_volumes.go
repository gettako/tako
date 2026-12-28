package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// MountedVolume is a volume or a folder of the node that a container of a stack mounts.
type MountedVolume struct {
	Service string `json:"service"`
	// Type is "volume" or "bind", whose Name is the path on the node.
	Type   string `json:"type"`
	Name   string `json:"name"`
	Target string `json:"target"`
	// SizeBytes is missing for a bind, and when Docker could not tell.
	SizeBytes *int64 `json:"sizeBytes,omitempty"`
}

// ComposeVolumes asks the node of a Compose service what its containers mount.
func (o *Orchestrator) ComposeVolumes(ctx context.Context, srv db.Service) ([]MountedVolume, error) {
	msg, err := o.DispatchContainerActionWithResult(ctx, srv.NodeID, "tako-app-"+srv.Slug, "compose-volumes", 30*time.Second)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unsupported action") {
			return nil, errors.New("the node's agent is too old for this, update the node first")
		}
		return nil, err
	}
	var out []MountedVolume
	if json.Unmarshal([]byte(msg), &out) != nil || out == nil {
		return nil, errors.New("the agent sent an unreadable answer")
	}
	return out, nil
}
