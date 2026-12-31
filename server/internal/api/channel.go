package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/store"
	protoversion "gettako.dev/tako/proto/version"
)

// The cluster runs one channel and every node moves together. Stable pulls the images of a
// release; nightly builds the head of main on each node.
const (
	channelStable  = "stable"
	channelNightly = "nightly"
)

// currentChannel is the channel this server's build belongs to.
func currentChannel() string { return normalizeChannel(buildinfo.Channel) }

// compat is what decides whether a build can take over a cluster's data and agents: the newest
// database migration it knows and the master and agent protocol it speaks.
type compat struct {
	Schema   int
	Protocol int
}

// ChannelTarget is the build a channel would install.
type ChannelTarget struct {
	Label           string `json:"label"` // v0.3.1, or main@abc1234
	Tag             string `json:"tag,omitempty"`
	Commit          string `json:"commit"`
	SchemaVersion   int    `json:"schemaVersion"`
	ProtocolVersion int    `json:"protocolVersion"`
}

// ChannelOption says whether the cluster can move to a channel, and why not or what it costs.
type ChannelOption struct {
	Channel              string         `json:"channel"`
	Current              bool           `json:"current,omitempty"`
	Allowed              bool           `json:"allowed"`
	RequiresConfirmation bool           `json:"requiresConfirmation,omitempty"`
	Reason               string         `json:"reason,omitempty"`
	Target               *ChannelTarget `json:"target,omitempty"`
}

// ChannelInfo is what GET /system/channel returns.
type ChannelInfo struct {
	Channel         string          `json:"channel"`
	SchemaVersion   int             `json:"schemaVersion"`
	ProtocolVersion int             `json:"protocolVersion"`
	Options         []ChannelOption `json:"options"`
}

// decideSwitch is the gate on moving a cluster from one channel to another. Moving to a build
// whose database schema or agent protocol is older than what runs now would put an older
// program on newer data, so it is refused, whichever channel it is. Moving from stable to
// nightly is otherwise allowed, but only once the operator has confirmed what it closes off.
func decideSwitch(from, to string, running compat, target *ChannelTarget, targetErr error) ChannelOption {
	opt := ChannelOption{Channel: to, Target: target}
	if from == to {
		opt.Current = true
		return opt
	}
	if targetErr != nil || target == nil {
		opt.Reason = fmt.Sprintf("Could not read the %s build from GitHub, so the move cannot be checked and is not offered. Try again in a moment.", to)
		if targetErr != nil {
			opt.Reason += " (" + targetErr.Error() + ")"
		}
		opt.Target = nil
		return opt
	}
	var behind []string
	if target.SchemaVersion < running.Schema {
		behind = append(behind, fmt.Sprintf("database schema %d, this cluster runs %d", target.SchemaVersion, running.Schema))
	}
	if target.ProtocolVersion < running.Protocol {
		behind = append(behind, fmt.Sprintf("agent protocol %d, this cluster runs %d", target.ProtocolVersion, running.Protocol))
	}
	if len(behind) > 0 {
		opt.Reason = fmt.Sprintf("The %s build (%s) carries ", to, target.Label)
		for i, b := range behind {
			if i > 0 {
				opt.Reason += " and "
			}
			opt.Reason += b
		}
		opt.Reason += ". Moving to it would put an older program on newer data, so it is refused."
		if to == channelStable {
			opt.Reason += " Wait for the next stable release, or restore a snapshot taken before this cluster left stable; everything written since that snapshot is lost."
		}
		return opt
	}
	opt.Allowed = true
	if to == channelNightly {
		opt.RequiresConfirmation = true
		opt.Reason = "Nightly follows every commit on main and migrates the database forward. The way back stays closed until a stable release catches up with the schema. A snapshot is taken first."
	}
	return opt
}

// switchTarget resolves the build a channel installs: the newest release for stable, the head
// of main for nightly, each with the schema and protocol versions it carries.
func switchTarget(ctx context.Context, channel string) (*ChannelTarget, error) {
	t := &ChannelTarget{}
	switch channel {
	case channelStable:
		tag, commit := latestReleaseTarget(ctx)
		if tag == "" || commit == "" {
			return nil, errors.New("no release found")
		}
		t.Tag, t.Commit, t.Label = tag, commit, tag
	case channelNightly:
		commit := nightlyHead(ctx)
		if commit == "" {
			return nil, errors.New("no commit found on main")
		}
		t.Commit, t.Label = commit, "main@"+short(commit)
	default:
		return nil, fmt.Errorf("unknown channel %q", channel)
	}
	c, err := compatAt(ctx, t.Commit)
	if err != nil {
		return nil, err
	}
	t.SchemaVersion, t.ProtocolVersion = c.Schema, c.Protocol
	return t, nil
}

var (
	compatMu    sync.Mutex
	compatCache = map[string]compat{} // a commit never changes, so what it carries is cached for good
	protocolRe  = regexp.MustCompile(`(?m)^const Protocol = (\d+)\s*$`)
)

// compatAt reads the schema and protocol versions a commit carries from GitHub: the newest file
// in its migrations directory, and the Protocol constant. A commit from before the protocol
// version existed spoke the first protocol.
func compatAt(ctx context.Context, commit string) (compat, error) {
	compatMu.Lock()
	cached, ok := compatCache[commit]
	compatMu.Unlock()
	if ok {
		return cached, nil
	}
	var c compat

	body, status, err := githubContents(ctx, "server/internal/store/migrations", commit, "application/vnd.github+json")
	if err != nil {
		return c, err
	}
	if status != http.StatusOK {
		return c, fmt.Errorf("github returned %d for the migrations of %s", status, short(commit))
	}
	var entries []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return c, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if c.Schema = store.NewestMigration(names); c.Schema == 0 {
		return c, fmt.Errorf("no migrations found at %s", short(commit))
	}

	body, status, err = githubContents(ctx, "api/proto/version/version.go", commit, "application/vnd.github.raw")
	switch {
	case err != nil:
		return c, err
	case status == http.StatusNotFound:
		c.Protocol = 1
	case status != http.StatusOK:
		return c, fmt.Errorf("github returned %d for the protocol version of %s", status, short(commit))
	default:
		m := protocolRe.FindSubmatch(body)
		if m == nil {
			return c, fmt.Errorf("the protocol version at %s is not readable", short(commit))
		}
		c.Protocol, _ = strconv.Atoi(string(m[1]))
	}

	compatMu.Lock()
	compatCache[commit] = c
	compatMu.Unlock()
	return c, nil
}

func githubContents(ctx context.Context, path, ref, accept string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+"/repos/gettako/tako/contents/"+path+"?ref="+url.QueryEscape(ref), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Tako-Platform-Updater")
	req.Header.Set("Accept", accept)
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return b, resp.StatusCode, err
}

// runningCompat is what this cluster runs now: the schema its database is at, which can be
// ahead of this build's own, and the protocol of the build that serves it.
func runningCompat(ctx context.Context, db *sql.DB) (compat, error) {
	schema, err := store.CurrentSchema(ctx, db)
	return compat{Schema: schema, Protocol: protoversion.Protocol}, err
}

// channelOptions rates a move to each channel from the one this cluster runs.
func channelOptions(ctx context.Context, running compat) []ChannelOption {
	from := currentChannel()
	var opts []ChannelOption
	for _, to := range []string{channelStable, channelNightly} {
		if to == from {
			opts = append(opts, decideSwitch(from, to, running, nil, nil))
			continue
		}
		target, err := switchTarget(ctx, to)
		opts = append(opts, decideSwitch(from, to, running, target, err))
	}
	return opts
}
