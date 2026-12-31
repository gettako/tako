package geoip

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"net/netip"
	"sync"
)

// Unknown is the code of all addresses that the database does not know, private ones among them.
const Unknown = ""

// Nobody is the list of a code without addresses.
const Nobody = "AA"

// ErrNoDatabase means that this image was built without the database.
var ErrNoDatabase = errors.New("this Tako has no database of these addresses")

// packed keeps the ranges that were asked for, as each search reads the whole database.
type packed struct {
	mu     sync.Mutex
	ranges map[string]string
}

// Ranges returns all addresses of each code, packed as Fugu reads its lists. A code is a country or
// the number of a network, whichever the database has. One that it does not know has no addresses.
func (r *Reader) Ranges(codes ...string) (map[string]string, error) {
	if r == nil || r.db == nil {
		return nil, ErrNoDatabase
	}
	r.packed.mu.Lock()
	defer r.packed.mu.Unlock()
	out, search := map[string]string{}, map[string]*packer{}
	for _, code := range codes {
		if text, ok := r.packed.ranges[code]; ok {
			out[code] = text
		} else {
			search[code] = &packer{}
		}
	}
	if len(search) == 0 {
		return out, nil
	}
	if err := r.search(search); err != nil {
		return nil, err
	}
	if r.packed.ranges == nil {
		r.packed.ranges = map[string]string{}
	}
	for code, p := range search {
		out[code] = p.text()
		r.packed.ranges[code] = out[code]
	}
	return out, nil
}

func (r *Reader) search(codes map[string]*packer) error {
	var v4, v6 uint64 // where the last range ended
	unknown := codes[Unknown]
	between := func(end *uint64, first uint64, add func(*packer, uint64, uint64)) {
		if unknown != nil && first > *end {
			add(unknown, *end, first)
		}
	}
	for res := range r.db.Networks() {
		var rec record
		if err := res.Decode(&rec); err != nil {
			return err
		}
		network := res.Prefix()
		first, end, ok := bounds(network)
		if !ok {
			continue
		}
		at, add := &v6, (*packer).addV6
		if network.Addr().Is4() {
			at, add = &v4, (*packer).addV4
		}
		between(at, first, add)
		*at = end
		if p := codes[rec.code(network.Addr())]; p != nil {
			add(p, first, end)
		}
	}
	between(&v4, 1<<32, (*packer).addV4)
	between(&v6, math.MaxUint64, (*packer).addV6)
	return nil
}

// bounds returns the first address of a network and the one after its last. IPv6 counts in networks
// of /64, and ends one too early at the very last of them, which nobody has.
func bounds(network netip.Prefix) (first, end uint64, ok bool) {
	addr, bits := network.Addr().Unmap(), network.Bits()
	if addr.Is4() {
		if network.Addr().Is4In6() {
			bits -= 96
		}
		ip := addr.As4()
		first = uint64(binary.BigEndian.Uint32(ip[:]))
		return first, first + 1<<(32-bits), true
	}
	ip := addr.As16()
	first = binary.BigEndian.Uint64(ip[:8])
	if bits > 64 {
		// The first part of a /64 stands for all of it.
		return first, first + 1, binary.BigEndian.Uint64(ip[8:]) == 0
	}
	if end = first + 1<<(64-bits); end <= first {
		end = math.MaxUint64
	}
	return first, end, true
}

// packer writes ranges in order. docs/configuration.md in gettako/fugu has the format.
type packer struct{ v4, v6 pack }

func (p *packer) addV4(first, end uint64) { p.v4.add(first, end) }
func (p *packer) addV6(first, end uint64) { p.v6.add(first, end) }

func (p *packer) text() string {
	p.v4.close()
	p.v6.close()
	out := binary.AppendUvarint(nil, p.v4.count)
	return base64.RawStdEncoding.EncodeToString(append(append(out, p.v4.bytes...), p.v6.bytes...))
}

type pack struct {
	bytes      []byte
	count      uint64
	written    uint64 // the end of the last range in bytes
	first, end uint64 // of the range that may still grow
}

func (p *pack) add(first, end uint64) {
	if first != p.end || p.end == 0 {
		p.close()
		p.first = first
	}
	p.end = end
}

func (p *pack) close() {
	if p.end <= p.first {
		return
	}
	p.bytes = binary.AppendUvarint(p.bytes, p.first-p.written)
	p.bytes = binary.AppendUvarint(p.bytes, p.end-p.first-1)
	p.count++
	p.written, p.first = p.end, p.end
}
