// Package version names the version of the wire protocol between the master and its agents.
//
// Protocol goes up when a change to the .proto files stops an agent of the previous version
// from working with the new master, or the reverse. Moving a cluster from nightly back to
// stable is refused when the stable release has a lower number than the build that runs now,
// so an unbumped breaking change would let that move through.
package version

// Protocol is the master and agent protocol version of this build.
const Protocol = 1
