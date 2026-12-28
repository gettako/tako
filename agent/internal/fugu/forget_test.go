package fugu

import (
	"context"
	"testing"

	"errors"
	"github.com/docker/docker/errdefs"
)

func TestForget(t *testing.T) {
	var ran []string
	var out string
	var code int
	var fails error
	m := &Manager{exec: func(_ context.Context, name, cmd string) (string, int, error) {
		ran = append(ran, name+" "+cmd)
		return out, code, fails
	}}
	for _, bad := range []string{"", "192.0.2.1; rm -rf /", "192.0.2.0/24", "fe80::1%$(id)"} {
		if m.Forget(t.Context(), bad) == nil || len(ran) > 0 {
			t.Fatalf("%q reached the shell: %v", bad, ran)
		}
	}
	if err := m.Forget(t.Context(), "2001:DB8::1"); err != nil || ran[0] != engineName+" cscli alerts delete --ip 2001:db8::1" {
		t.Errorf("%v %v", ran, err)
	}
	out, code = "one\nError: locked", 1
	if err := m.Forget(t.Context(), "192.0.2.1"); err == nil || err.Error() != "CrowdSec: Error: locked" {
		t.Errorf("a failure = %v", err)
	}
	if fails = errors.New("no Docker"); m.Forget(t.Context(), "192.0.2.1") == nil {
		t.Error("a failure looks like success")
	}
	if fails = errdefs.NotFound(errors.New("no such container")); m.Forget(t.Context(), "192.0.2.1") != nil {
		t.Error("without an engine there is nothing to delete")
	}
}
