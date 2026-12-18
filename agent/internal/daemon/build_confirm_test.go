package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteBuildConfirmation(t *testing.T) {
	dir := t.TempDir()
	if err := writeBuildConfirmation(dir, "43ddb30aa11b"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "ota-confirmed"))
	if strings.TrimSpace(string(b)) != "43ddb30aa11b" {
		t.Fatalf("got %q", b)
	}
}
