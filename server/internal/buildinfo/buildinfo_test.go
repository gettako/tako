package buildinfo

import "testing"

func TestLabel(t *testing.T) {
	cases := []struct{ channel, commit, want string }{
		{"dev", "43ddb30aa11bb22cc33dd44ee55ff66778899aab", "dev+43ddb30"},
		{"nightly", "abc1234", "nightly+abc1234"},
		{"", "abc1234567", "dev+abc1234"},
		{"stable", "", "stable+unknown"},
		{"dev", "  ", "dev+unknown"},
	}
	for _, c := range cases {
		if got := Label(c.channel, c.commit); got != c.want {
			t.Errorf("Label(%q, %q) = %q, want %q", c.channel, c.commit, got, c.want)
		}
	}
}

func TestCompare(t *testing.T) {
	const (
		old = "2026-12-01T10:00:00Z"
		cur = "2026-12-18T10:00:00Z"
	)
	cases := []struct{ name, agentCommit, agentTime, want string }{
		{"same commit", "aaa", cur, StatusCurrent},
		{"older build", "bbb", old, StatusBehind},
		{"newer build", "ccc", "2026-12-19T00:00:00Z", StatusAhead},
		{"no report", "", "", StatusUnknown},
		{"commit differs, no build time", "ddd", "", StatusDiffers},
		{"commit differs, same time", "eee", cur, StatusDiffers},
	}
	for _, c := range cases {
		if got := compare("aaa", cur, c.agentCommit, c.agentTime); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if got := compare("", "", "bbb", old); got != StatusDiffers {
		t.Errorf("server without build info: got %s, want %s", got, StatusDiffers)
	}
}

func TestLabelNamesTheRelease(t *testing.T) {
	commit, version := Commit, Version
	t.Cleanup(func() { Commit, Version = commit, version; SetReleases(nil) })
	Commit, Version = "aaaaaaaaaa", "v0.3.1-rc.2"

	check := func(channel, commit, want string) {
		t.Helper()
		if got := Label(channel, commit); got != want {
			t.Errorf("Label(%q, %q) = %q, want %q", channel, commit, got, want)
		}
	}
	// GitHub was not reached so far: only this build and agents of the same one have a name.
	check("stable", "aaaaaaaaaa", "v0.3.1-rc.2")
	check("stable", "bbbbbbbbbb", "stable+bbbbbbb")
	check("nightly", "aaaaaaaaaa", "nightly+aaaaaaa")

	SetReleases(map[string]string{"aaaaaaaaaa": "v0.3.1", "bbbbbbbbbb": "v0.3.0"})
	check("stable", "aaaaaaaaaa", "v0.3.1")
	check("stable", "bbbbbbbbbb", "v0.3.0")
	check("nightly", "bbbbbbbbbb", "nightly+bbbbbbb")
}
