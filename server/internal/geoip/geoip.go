// Package geoip looks up the country and the network of an IP address in local
// MaxMind DB files (DB-IP Lite Country and ASN). The lookup is offline: no address leaves the
// process, and nothing is cached or stored.
package geoip

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"

	"github.com/oschwald/maxminddb-golang/v2"
)

// Attribution is the credit the DB-IP Lite licence (CC BY 4.0) requires.
const Attribution = "IP geolocation by DB-IP.com (CC BY 4.0)"

// Reader resolves addresses to ISO 3166-1 alpha-2 country codes.
type Reader struct {
	db     *maxminddb.Reader
	packed packed
}

// record is what one of the databases has for an address.
type record struct {
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
	Number int    `maxminddb:"autonomous_system_number"`
	Owner  string `maxminddb:"autonomous_system_organization"`
}

// code is the country, or the number of the network.
func (r record) code(ip netip.Addr) string {
	switch {
	case !isPublic(ip.Unmap()) || strings.EqualFold(r.Country.ISOCode, "ZZ"): // nobody's
		return Unknown
	case r.Country.ISOCode == "" && r.Number != 0:
		return strconv.Itoa(r.Number)
	}
	return strings.ToUpper(r.Country.ISOCode)
}

// Open loads the database at path. A missing file is the normal case when the
// image was built without one; the caller treats the error as "unavailable".
func Open(path string) (*Reader, error) {
	db, err := maxminddb.Open(path)
	if err != nil {
		return nil, err
	}
	return &Reader{db: db}, nil
}

// Close releases the database.
func (r *Reader) Close() error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.Close()
}

// Network returns the number and the owner of the autonomous system that ip is
// in, or zero values as Country does. It needs the ASN database.
func (r *Reader) Network(ip string) (number int, owner string) {
	var rec record
	if !r.lookup(ip, &rec) {
		return 0, ""
	}
	return rec.Number, rec.Owner
}

// Country returns the upper case country code for ip, or "" when the address
// is invalid, private, or not in the database. Safe on a nil Reader.
func (r *Reader) Country(ip string) string {
	return r.Code(ip)
}

// Code returns the country of ip, or the number of its network as text, whichever the database has.
func (r *Reader) Code(ip string) string {
	var rec record
	if !r.lookup(ip, &rec) {
		return Unknown
	}
	addr, _ := parseClientIP(ip)
	return rec.code(addr)
}

func (r *Reader) lookup(ip string, into *record) bool {
	if r == nil || r.db == nil {
		return false
	}
	addr, err := parseClientIP(ip)
	if err != nil || !isPublic(addr) {
		return false
	}
	res := r.db.Lookup(addr)
	return res.Found() && res.Decode(into) == nil
}

func parseClientIP(s string) (netip.Addr, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return netip.Addr{}, errors.New("empty")
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap(), nil
	}
	a, err := netip.ParseAddr(strings.Trim(s, "[]"))
	if err != nil {
		return netip.Addr{}, err
	}
	return a.Unmap(), nil
}

func isPublic(a netip.Addr) bool {
	return a.IsValid() && !a.IsPrivate() && !a.IsLoopback() && !a.IsLinkLocalUnicast() &&
		!a.IsLinkLocalMulticast() && !a.IsMulticast() && !a.IsUnspecified()
}

// ClientIP picks the visitor address out of a proxied request. Behind a CDN or
// load balancer the TCP peer is the proxy, so the headers a trusted proxy sets
// come first: CF-Connecting-IP, then the left most public X-Forwarded-For
// entry, then the peer itself. Only call this with values Traefik logged
// after its own trustedIPs check, otherwise a visitor can forge them.
func ClientIP(cfConnecting, xForwardedFor, peer string) string {
	if a, err := parseClientIP(cfConnecting); err == nil && isPublic(a) {
		return a.String()
	}
	for _, part := range strings.Split(xForwardedFor, ",") {
		if a, err := parseClientIP(part); err == nil && isPublic(a) {
			return a.String()
		}
	}
	return peer
}
