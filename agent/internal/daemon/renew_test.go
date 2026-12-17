package daemon

import (
	"crypto/x509"
	"testing"
	"time"
)

func TestRenewDueAtTwoThirdsOfLifetime(t *testing.T) {
	start := time.Now()
	leaf := &x509.Certificate{NotBefore: start, NotAfter: start.Add(90 * 24 * time.Hour)}
	if renewDue(leaf, start.Add(59*24*time.Hour)) {
		t.Fatal("must not renew before 2/3 of lifetime")
	}
	if !renewDue(leaf, start.Add(61*24*time.Hour)) {
		t.Fatal("must renew after 2/3 of lifetime")
	}
}
