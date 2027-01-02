package orchestrator

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// FuguCaught is a request that matched a rule, as Fugu logged it a moment ago. Later it is a FuguEvent.
type FuguCaught struct {
	ID       string
	At       time.Time
	ClientIP netip.Addr
	Method   string
	Host     string
	Path     string
	Query    string
	Stopped  bool
}

// FuguLog is the end of the log of a node's Fugu.
type FuguLog struct {
	Caught []FuguCaught
	banned []fuguLine
}

// ReadFuguLog reads the last lines from the node itself, because the events come with the next
// heartbeat only.
func (o *Orchestrator) ReadFuguLog(ctx context.Context, nodeID string, lines int) (FuguLog, error) {
	text, err := o.DispatchContainerLogs(ctx, nodeID, "tako-fugu", lines)
	if err != nil {
		return FuguLog{}, err
	}
	out := parseFuguLog(text)
	out.Caught = slices.DeleteFunc(out.Caught, func(c FuguCaught) bool { return o.fuguTests.ours(c.ID, c.Path) })
	return out, nil
}

func parseFuguLog(text string) FuguLog {
	var out FuguLog
	for raw := range strings.SplitSeq(text, "\n") {
		// Docker puts a time before each line.
		start := strings.IndexByte(raw, '{')
		var l fuguLine
		if start < 0 || json.Unmarshal([]byte(raw[start:]), &l) != nil {
			continue
		}
		switch l.Action {
		case "banned":
			out.banned = append(out.banned, l)
		case "blocked", "would_block":
			ip, err := netip.ParseAddr(l.ClientIP)
			if err != nil {
				continue
			}
			out.Caught = append(out.Caught, FuguCaught{
				ID: l.ID, At: l.TS, ClientIP: ip.Unmap(), Method: l.Method, Host: l.Host, Path: l.Path, Query: l.Query,
				Stopped: l.Action == "blocked",
			})
		}
	}
	return out
}
