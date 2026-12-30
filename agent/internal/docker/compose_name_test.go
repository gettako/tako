package docker

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A node keeps the name its compose file was installed with: docker-compose.yml up to v0.8 (#590).
func TestUpdatesWorkWithBothComposeNames(t *testing.T) {
	for _, name := range []string{"compose.yaml", "docker-compose.yml"} {
		t.Run(name, func(t *testing.T) {
			r := stableRig(t)
			must(t, os.Rename(filepath.Join(r.dir, "docker-compose.yml"), filepath.Join(r.dir, name)))
			if exit, st, calls := r.run("TAG=v0.4.0"); exit != 0 || st["state"] != "done" || !strings.Contains(r.file(name), "tako-agent:v0.4.0") {
				t.Fatalf("exit %d %v\n%s\n%s", exit, st, calls, r.file(name))
			}
			files, _ := filepath.Glob(filepath.Join(r.dir, "*compose.y*ml"))
			if len(files) != 1 {
				t.Errorf("one compose file has to stay, got %v", files)
			}
		})
	}
}

func TestTraefikUpdateChangesTheComposeFileThatIsThere(t *testing.T) {
	for _, name := range []string{"compose.yaml", "docker-compose.yml"} {
		dir, bin := t.TempDir(), t.TempDir()
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("    image: traefik:latest\n"), 0o600))
		must(t, os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\n"), 0o755))
		must(t, os.WriteFile(filepath.Join(bin, "chroot"), []byte("#!/bin/sh\nshift\nexec \"$@\"\n"), 0o755))
		cmd := exec.Command("sh", "-c", strings.ReplaceAll(traefikUpdateCmd(), "/opt/tako", dir))
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		got, _ := os.ReadFile(filepath.Join(dir, name))
		if files, _ := os.ReadDir(dir); string(got) != "    image: "+TraefikImage+"\n" || len(files) != 1 {
			t.Errorf("%s = %q, files %v", name, got, files)
		}
	}
}
