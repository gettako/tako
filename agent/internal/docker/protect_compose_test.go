package docker

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// #467: the first update to a version that protects the file still ran the script that does not.
func TestProtectComposeCommand(t *testing.T) {
	root := t.TempDir()
	run := func() {
		t.Helper()
		if out, err := exec.Command("sh", "-c", protectComposeCommand(root)).CombinedOutput(); err != nil || len(out) > 0 {
			t.Fatalf("%v: %s", err, out)
		}
	}
	run() // nothing there

	dir := filepath.Join(root, "opt", "tako")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, name := range []string{"compose.yaml", "docker-compose.yml"} {
		files = append(files, filepath.Join(dir, name), filepath.Join(dir, name+".rollback"))
	}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run()
	for _, f := range files {
		if info, err := os.Stat(f); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s = %v, %v", f, info.Mode(), err)
		}
	}
}
