package docker

import (
	"fmt"
	"testing"

	"github.com/docker/docker/api/types/network"
)

func TestAddressesOfTheHost(t *testing.T) {
	got := parseAddresses(`1: lo    inet 127.0.0.1/8 scope host lo\       valid_lft forever preferred_lft forever
2: eth0    inet 198.51.100.4/24 brd 198.51.100.255 scope global eth0\       valid_lft forever
2: eth0    inet6 2001:db8::4/64 scope global \       valid_lft forever
3: ppp0    inet 10.9.0.1 peer 10.9.0.2/32 scope global ppp0\       valid_lft forever
4: docker0    inet 172.17.0.1/16 brd 172.17.255.255 scope global docker0
something else
`)
	if want := "[127.0.0.1/32 198.51.100.4/32 2001:db8::4/128 10.9.0.1/32 172.17.0.1/32]"; fmt.Sprint(got) != want {
		t.Errorf("got %v, want %s", got, want)
	}
}

func TestNetworksOfDocker(t *testing.T) {
	with := func(driver string, subnets ...string) network.Summary {
		n := network.Summary{Driver: driver}
		for _, s := range subnets {
			n.IPAM.Config = append(n.IPAM.Config, network.IPAMConfig{Subnet: s})
		}
		return n
	}
	got := dockerSubnets([]network.Summary{
		with("bridge", "172.18.0.0/16", "fd00:18::/64"), with("overlay", "10.0.1.0/24"), with("host"), with("null"),
		with("macvlan", "192.168.1.0/24"), with("ipvlan", "192.168.2.0/24"),
	})
	if want := "[172.18.0.0/16 fd00:18::/64 10.0.1.0/24]"; fmt.Sprint(got) != want {
		t.Errorf("got %v, want %s", got, want)
	}
}
