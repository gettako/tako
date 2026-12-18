package deploy

import "testing"

func TestRedactCredentials(t *testing.T) {
	u := "https://x-access-token:ghs_secret@github.com/o/r"
	if got := redactCredentials(u, u); got != "https://x-access-token:***@github.com/o/r" {
		t.Fatalf("got %q", got)
	}
	if got := redactCredentials("fatal: auth failed for ghs_secret", u); got != "fatal: auth failed for ***" {
		t.Fatalf("got %q", got)
	}
	plain := "https://github.com/o/r"
	if got := redactCredentials(plain, plain); got != plain {
		t.Fatalf("got %q", got)
	}
}
