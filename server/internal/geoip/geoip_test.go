package geoip

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

func buildDB(t *testing.T) string {
	t.Helper()
	w, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: "DBIP-Country-Lite", RecordSize: 24, IncludeReservedNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	add := func(cidr, code string) {
		_, n, _ := net.ParseCIDR(cidr)
		if err := w.Insert(n, mmdbtype.Map{"country": mmdbtype.Map{"iso_code": mmdbtype.String(code)}}); err != nil {
			t.Fatal(err)
		}
	}
	add("8.8.8.0/24", "US")
	add("103.10.0.0/16", "ID")
	add("2001:db8::/32", "JP")
	path := filepath.Join(t.TempDir(), "c.mmdb")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := w.WriteTo(f); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCountry(t *testing.T) {
	r, err := Open(buildDB(t))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cases := map[string]string{
		"8.8.8.8":        "US",
		"103.10.4.9":     "ID",
		"103.10.4.9:443": "ID",
		"2001:db8::1":    "JP",
		"::ffff:8.8.8.8": "US",
		"1.2.3.4":        "",
		"10.0.0.1":       "",
		"127.0.0.1":      "",
		"not an ip":      "",
		"":               "",
	}
	for in, want := range cases {
		if got := r.Country(in); got != want {
			t.Errorf("Country(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNilReaderIsUnavailable(t *testing.T) {
	var r *Reader
	if r.Country("8.8.8.8") != "" || r.Close() != nil {
		t.Fatal("a nil reader must answer nothing")
	}
}

func TestMissingFile(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "none.mmdb")); err == nil {
		t.Fatal("expected an error for a missing file")
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct{ cf, xff, peer, want string }{
		{"203.0.113.5", "198.51.100.1", "172.18.0.2", "203.0.113.5"},
		{"", "10.0.0.2, 198.51.100.7, 172.16.0.1", "172.18.0.2", "198.51.100.7"},
		{"", "", "172.18.0.2", "172.18.0.2"},
		{"10.1.1.1", "", "172.18.0.2", "172.18.0.2"},
		{"garbage", "also garbage", "8.8.8.8", "8.8.8.8"},
	}
	for _, c := range cases {
		if got := ClientIP(c.cf, c.xff, c.peer); got != c.want {
			t.Errorf("ClientIP(%q,%q,%q) = %q, want %q", c.cf, c.xff, c.peer, got, c.want)
		}
	}
}
