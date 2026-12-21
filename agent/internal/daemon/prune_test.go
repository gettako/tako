package daemon

import (
	"context"
	"strings"
	"testing"
)

func TestPruneRejectsBrokenOptions(t *testing.T) {
	ok, msg := (&Daemon{}).runPrune(context.Background(), "prune:{nope")
	if ok || !strings.Contains(msg, "invalid prune options") {
		t.Fatalf("ok=%v msg=%q", ok, msg)
	}
}

// A prune that cannot reach Docker is a failed prune with the reason, not a success.
func TestPruneFailsWithoutDocker(t *testing.T) {
	for _, action := range []string{"prune", `prune:{"buildCache":false}`} {
		ok, msg := (&Daemon{}).runPrune(context.Background(), action)
		if ok || !strings.Contains(msg, "docker client not available") {
			t.Fatalf("%s: ok=%v msg=%q", action, ok, msg)
		}
	}
}
