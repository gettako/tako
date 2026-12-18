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
