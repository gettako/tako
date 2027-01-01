package daemon

import (
	"fmt"
	"testing"
)

// Behind NAT no interface of the node has its public address.
func TestTheAddressesInTheSettingsAreTheNode(t *testing.T) {
	got := settingsAddresses(Config{PublicIP: " 198.51.100.4 ", IPAddress: "::ffff:10.0.0.4"})
	if fmt.Sprint(got) != "[198.51.100.4/32 10.0.0.4/32]" {
		t.Errorf("got %v", got)
	}
	if got := settingsAddresses(Config{PublicIP: "", IPAddress: "node.example.com"}); len(got) != 0 {
		t.Errorf("not addresses: %v", got)
	}
}
