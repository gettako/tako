package api

import (
	"os"
	"path/filepath"
	"testing"
)

// #590: a new install writes compose.yaml. A node that has docker-compose.yml keeps it, and so does a
// release whose agent knows no other name.
func TestInstallerComposeFileName(t *testing.T) {
	for _, tt := range []struct{ has, channel, tag, want string }{
		{"", "nightly", "", "compose.yaml"},
		{"", "stable", "v0.9.0", "compose.yaml"},
		{"", "stable", "v1.0.0-rc.1", "compose.yaml"},
		{"", "stable", "v0.8.0", "docker-compose.yml"},
		{"docker-compose.yml", "nightly", "", "docker-compose.yml"},
		{"docker-compose.yml", "stable", "v1.0.0", "docker-compose.yml"},
		{"compose.yaml", "stable", "v1.0.0", "compose.yaml"},
	} {
		dir := t.TempDir()
		if tt.has != "" {
			if err := os.WriteFile(filepath.Join(dir, tt.has), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := runInstallerLib(t, dir, `CHANNEL="$C" TAKO_VERSION_TAG="$V"; compose_file "$PWD"`, "C="+tt.channel, "V="+tt.tag); got != filepath.Join(dir, tt.want) {
			t.Errorf("%+v: got %s", tt, got)
		}
	}
}
