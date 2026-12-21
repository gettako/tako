package docker

import "testing"

func TestImageTag(t *testing.T) {
	cases := map[string]string{
		"traefik:v3.8.3":                 "v3.8.3",
		"traefik:latest":                 "latest",
		"traefik":                        "",
		"localhost:5000/traefik":         "",
		"localhost:5000/traefik:v3.8.3":  "v3.8.3",
		"traefik:v3.8.3@sha256:abcdef":   "v3.8.3",
		"traefik@sha256:abcdef":          "",
		"docker.io/library/traefik:v3.1": "v3.1",
		"":                               "",
	}
	for in, want := range cases {
		if got := ImageTag(in); got != want {
			t.Errorf("ImageTag(%q) = %q, want %q", in, got, want)
		}
	}
	if ImageTag(TraefikImage) == "" {
		t.Error("the pinned image must carry a tag")
	}
}
