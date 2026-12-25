package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #426: the master served its Traefik files from the database, so a change made on the node never
// showed, and the console could not warn before saving over it.
func TestMasterTraefikFilesComeFromTheDisk(t *testing.T) {
	previous := consoleTraefikDir
	consoleTraefikDir = t.TempDir()
	t.Cleanup(func() { consoleTraefikDir = previous })
	dynamic := filepath.Join(consoleTraefikDir, "dynamic")
	if err := os.Mkdir(dynamic, 0o755); err != nil {
		t.Fatal(err)
	}
	orch, call := newWorkerFilesTest(t, nil)
	if _, err := orch.DB().Exec("UPDATE nodes SET role = 'leader'"); err != nil {
		t.Fatal(err)
	}
	onNode := filepath.Join(dynamic, "mine.yml")

	if w := call(http.MethodPut, "/mine.yml", `{"content":"# v1"}`); w.Code != http.StatusOK {
		t.Fatalf("save = %d %s", w.Code, w.Body)
	}
	if b, _ := os.ReadFile(onNode); string(b) != "# v1" {
		t.Fatalf("on the node: %q", b)
	}

	if err := os.WriteFile(onNode, []byte("# v2 on node"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := call(http.MethodGet, "/mine.yml", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "# v2 on node") {
		t.Errorf("read after a change on the node = %d %s", w.Code, w.Body)
	}

	if err := os.Remove(onNode); err != nil {
		t.Fatal(err)
	}
	if w := call(http.MethodGet, "/mine.yml", ""); w.Code != http.StatusNotFound {
		t.Errorf("read of a file removed on the node = %d %s", w.Code, w.Body)
	}
	if w := call(http.MethodGet, "", ""); strings.Contains(w.Body.String(), "mine.yml") {
		t.Errorf("the list still has the removed file: %s", w.Body)
	}

	// A folder in its place cannot be written.
	if err := os.Mkdir(onNode, 0o755); err != nil {
		t.Fatal(err)
	}
	if w := call(http.MethodPut, "/mine.yml", `{"content":"# v3"}`); w.Code != http.StatusInternalServerError {
		t.Errorf("a save that did not reach the disk = %d %s", w.Code, w.Body)
	}
}
