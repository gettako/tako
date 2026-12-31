package geoip

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net/netip"
	"os"
	"testing"
)

// unpack reads a list as Fugu does.
func unpack(t testing.TB, text string) (v4, v6 [][2]uint64) {
	t.Helper()
	raw, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	number := func() uint64 {
		n, size := binary.Uvarint(raw)
		if size <= 0 {
			t.Fatal("broken number")
		}
		raw = raw[size:]
		return n
	}
	take := func(after uint64) [2]uint64 {
		first := after + number()
		return [2]uint64{first, first + number()}
	}
	at := uint64(0)
	for range number() {
		v4 = append(v4, take(at))
		at = v4[len(v4)-1][1] + 1
	}
	for at = 0; len(raw) > 0; at = v6[len(v6)-1][1] + 1 {
		v6 = append(v6, take(at))
	}
	return v4, v6
}

func holds(v4, v6 [][2]uint64, ip netip.Addr) bool {
	list, at := v6, uint64(0)
	if ip.Is4() {
		b := ip.As4()
		list, at = v4, uint64(binary.BigEndian.Uint32(b[:]))
	} else {
		b := ip.As16()
		at = binary.BigEndian.Uint64(b[:8])
	}
	for _, r := range list {
		if r[0] <= at && at <= r[1] {
			return true
		}
	}
	return false
}

func TestRangesHoldTheAddressesOfACode(t *testing.T) {
	r, err := Open(buildDB(t))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for range 2 { // the second time from memory
		lists, err := r.Ranges("US", "ID", "JP", "FR", Unknown)
		if err != nil || len(lists) != 5 {
			t.Fatal(lists, err)
		}
		if lists["FR"] != Nobody {
			t.Errorf("an unknown code has %q", lists["FR"])
		}
		for _, address := range []string{"0.0.0.0", "8.8.7.255", "8.8.8.0", "8.8.8.255", "8.8.9.0", "10.0.0.1", "103.10.255.255",
			"103.11.0.0", "255.255.255.255", "::1", "2001:db7:ffff::", "2001:db8::1", "2001:db8:ffff:ffff::", "2001:db9::", "fd00::1"} {
			ip := netip.MustParseAddr(address)
			for code, text := range lists {
				v4, v6 := unpack(t, text)
				if got, want := holds(v4, v6, ip), r.Code(address) == code; got != want {
					t.Errorf("%s in %q: %v, want %v", address, code, got, want)
				}
			}
		}
	}
	if _, err := (*Reader)(nil).Ranges("ID"); !errors.Is(err, ErrNoDatabase) {
		t.Error(err)
	}
}

// TestRangesOfTheRealDatabase needs GEOIP_REAL, the path of a database.
func TestRangesOfTheRealDatabase(t *testing.T) {
	path := os.Getenv("GEOIP_REAL")
	if path == "" {
		t.Skip("GEOIP_REAL is not set")
	}
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	codes := []string{"ID", "US", "CN", "RU", "SG", Unknown}
	lists, err := r.Ranges(codes...)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range codes {
		v4, v6 := unpack(t, lists[code])
		t.Logf("%q: %d KB, %d and %d ranges", code, len(lists[code])/1024, len(v4), len(v6))
		for i := range 20_000 {
			ip := netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, rand.Uint32())))
			if i%2 == 0 {
				ip = netip.AddrFrom16([16]byte(binary.BigEndian.AppendUint64(binary.BigEndian.AppendUint64(nil, 0x2<<60|rand.Uint64()>>3), 1)))
			}
			if netip.MustParsePrefix("2002::/16").Contains(ip) {
				continue // the obsolete 6to4, which the database looks up as IPv4
			}
			if got, want := holds(v4, v6, ip), r.Code(ip.String()) == code; got != want {
				t.Fatalf("%s in %q: %v, want %v (%s)", ip, code, got, want, r.Code(ip.String()))
			}
		}
	}
}
