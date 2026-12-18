package docker

import "testing"

func TestParseComposeTarget(t *testing.T) {
	cases := []struct {
		in      string
		project string
		service string
		ok      bool
	}{
		{"compose:stack/app", "tako-app-stack", "app", true},
		{"compose:my stack/pg-bouncer", "tako-app-my-stack", "pg-bouncer", true},
		{"compose:stack/", "", "", false},
		{"compose:/app", "", "", false},
		{"compose:stack", "", "", false},
		{"tako-app-stack-app-1", "", "", false},
		{"app", "", "", false},
	}
	for _, tc := range cases {
		project, service, ok := ParseComposeTarget(tc.in)
		if ok != tc.ok || project != tc.project || service != tc.service {
			t.Errorf("ParseComposeTarget(%q) = (%q, %q, %v), want (%q, %q, %v)", tc.in, project, service, ok, tc.project, tc.service, tc.ok)
		}
	}
}
