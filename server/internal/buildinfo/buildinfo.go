// Package buildinfo carries the identity of this binary, set at build time:
//
//	-ldflags "-X gettako.dev/tako/internal/buildinfo.Commit=<sha> \
//	          -X gettako.dev/tako/internal/buildinfo.Channel=<dev|nightly|stable> \
//	          -X gettako.dev/tako/internal/buildinfo.BuildTime=<RFC 3339>"
//
// A binary built without them reports itself as an unidentified dev build.
package buildinfo

import (
	"strings"
	"time"
)

var (
	// Commit is the full git commit the binary was built from.
	Commit = ""
	// Channel is dev (built on the host from source), nightly or stable.
	Channel = "dev"
	// BuildTime is the build time in RFC 3339.
	BuildTime = ""
)

// ShortCommit returns the first 7 characters of commit, or "unknown" when empty.
func ShortCommit(commit string) string {
	commit = strings.TrimSpace(commit)
	if commit == "" {
		return "unknown"
	}
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// Label renders an identity as "<channel>+<short commit>", for example "dev+43ddb30".
func Label(channel, commit string) string {
	if channel == "" {
		channel = "dev"
	}
	return channel + "+" + ShortCommit(commit)
}

// String is the label of this binary.
func String() string { return Label(Channel, Commit) }

// Build states of an agent relative to this server.
const (
	StatusUnknown = "unknown" // the agent does not report its build (older than this field)
	StatusCurrent = "current" // same commit as this server
	StatusBehind  = "behind"  // built earlier than this server
	StatusAhead   = "ahead"   // built later than this server
	StatusDiffers = "differs" // different commit and the build times cannot order them
)

// Compare says how an agent's build relates to this server's. Commits alone cannot order two
// builds (there is no git history here), so differing commits are ordered by build time.
func Compare(agentCommit, agentBuildTime string) string {
	return compare(Commit, BuildTime, agentCommit, agentBuildTime)
}

func compare(serverCommit, serverTime, agentCommit, agentTime string) string {
	if strings.TrimSpace(agentCommit) == "" {
		return StatusUnknown
	}
	if agentCommit == serverCommit {
		return StatusCurrent
	}
	at, aerr := time.Parse(time.RFC3339, agentTime)
	st, serr := time.Parse(time.RFC3339, serverTime)
	if aerr != nil || serr != nil || at.Equal(st) {
		return StatusDiffers
	}
	if at.Before(st) {
		return StatusBehind
	}
	return StatusAhead
}
