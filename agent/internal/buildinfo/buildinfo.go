// Package buildinfo carries the identity of this binary, set at build time:
//
//	-ldflags "-X gettako.dev/tako/agent/internal/buildinfo.Commit=<sha> \
//	          -X gettako.dev/tako/agent/internal/buildinfo.Channel=<dev|nightly|stable> \
//	          -X gettako.dev/tako/agent/internal/buildinfo.BuildTime=<RFC 3339>"
//
// A binary built without them reports itself as an unidentified dev build.
package buildinfo

import "strings"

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
