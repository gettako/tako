package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteBuildConfirmation(t *testing.T) {
	dir := t.TempDir()
	for i, want := range []bool{true, false} {
		if updated, err := writeBuildConfirmation(dir, "43ddb30aa11b"); err != nil || updated != want {
			t.Fatalf("start %d: updated = %v, %v, want %v", i, updated, err, want)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "ota-confirmed"))
	if strings.TrimSpace(string(b)) != "43ddb30aa11b" {
		t.Fatalf("got %q", b)
	}
}
