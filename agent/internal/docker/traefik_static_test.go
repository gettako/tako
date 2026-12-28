package docker

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteTraefikStaticCommand(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "etc", "tako", "traefik")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "traefik.yml")
	if err := os.WriteFile(file, []byte("old: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}

	content := "entryPoints:\n  web:\n    address: \":80\" # it's 'quoted'\n"
	out, err := exec.Command("sh", "-c", writeTraefikStaticCommand(root, "/etc/tako/traefik/traefik.yml", []byte(content))).CombinedOutput()
	if err != nil {
		t.Fatalf("the command failed: %v: %s", err, out)
	}

	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content {
		t.Fatalf("traefik.yml = %q, want %q", got, content)
	}
	after, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	// Traefik mounts the file itself, so a new file in its place would stay unseen until it is recreated.
	if !os.SameFile(before, after) {
		t.Fatal("traefik.yml was replaced by a new file instead of being written in place")
	}
	if _, err := os.Stat(file + ".tako-new"); !os.IsNotExist(err) {
		t.Fatalf("the temporary copy was left behind: %v", err)
	}
}

func TestWriteTraefikStaticCommandKeepsTheFileWhenItCannotDecode(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "traefik.yml")
	if err := os.WriteFile(file, []byte("old: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := strings.Replace(writeTraefikStaticCommand(root, "/traefik.yml", []byte("new: true\n")), "base64 -d", "false", 1)
	if err := exec.Command("sh", "-c", cmd).Run(); err == nil {
		t.Fatal("the command succeeded without decoding the file")
	}
	got, _ := os.ReadFile(file)
	if string(got) != "old: true\n" {
		t.Fatalf("traefik.yml = %q, want it untouched", got)
	}
}

func TestTraefikStaticSourceIsChecked(t *testing.T) {
	for _, source := range []string{"/etc/tako/traefik/traefik.yml", "/srv/my traefik.yml", "/etc/'x'.yml", "relative.yml", "/etc/../root/traefik.yml"} {
		want := source == "/etc/tako/traefik/traefik.yml"
		if got := safeHostPath(source); got != want {
			t.Errorf("safeHostPath(%q) = %v, want %v", source, got, want)
		}
	}
}
