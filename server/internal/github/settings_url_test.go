package github

import "testing"

func TestSettingsURL(t *testing.T) {
	for want, c := range map[string]AppConfig{
		"https://github.com/organizations/acme/settings/apps/tako-1": {Slug: "tako-1", Owner: Owner{Login: "acme", Type: "Organization"}},
		"https://github.com/settings/apps/tako-1":                    {Slug: "tako-1", Owner: Owner{Login: "mira", Type: "User"}},
		"": {},
	} {
		if got := c.SettingsURL(); got != want {
			t.Errorf("%+v: %q, want %q", c.Owner, got, want)
		}
	}
}
