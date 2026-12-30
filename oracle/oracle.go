// SPDX-License-Identifier: Apache-2.0

// Package oracle provides independent Go references for tests and benchmarks.
// Prefix tables contain valid netip prefixes and may retain host bits.
package oracle

import (
	"math/bits"
	"net/netip"
	"slices"
)

// LPM returns the original index of the first longest match, or -1.
func LPM(table []netip.Prefix, addr netip.Addr) int {
	best, length := -1, -1
	for i, p := range table {
		if p.Bits() > length && p.Contains(addr) {
			best, length = i, p.Bits()
		}
	}
	return best
}

// Last returns the inclusive upper boundary in the original address family.
func Last(p netip.Prefix) netip.Addr {
	if !p.IsValid() {
		return netip.Addr{}
	}
	a := p.Addr()
	b := a.As16()
	for n, i := a.BitLen()-p.Bits(), len(b)-1; n > 0; n, i = n-8, i-1 {
		b[i] |= 0xff >> (8 - min(n, 8))
	}
	if a.Is4() {
		return netip.AddrFrom4([4]byte(b[12:]))
	}
	return netip.AddrFrom16(b)
}

// Intersection returns the common network, if one exists.
func Intersection(a, b netip.Prefix) (netip.Prefix, bool) {
	if !a.Overlaps(b) {
		return netip.Prefix{}, false
	}
	if b.Bits() > a.Bits() {
		a = b
	}
	return a.Masked(), true
}

type interval struct {
	first, last netip.Addr
}

// Aggregate unions closed intervals separately for each address family, then
// covers each interval greedily with aligned CIDRs. It leaves table untouched.
func Aggregate(table []netip.Prefix) []netip.Prefix {
	rows := make([]interval, len(table))
	for i, p := range table {
		rows[i] = interval{p.Masked().Addr(), Last(p)}
	}
	slices.SortFunc(rows, func(a, b interval) int {
		return a.first.Compare(b.first)
	})
	out := make([]netip.Prefix, 0, len(rows))
	for len(rows) != 0 {
		r := rows[0]
		rows = rows[1:]
		for len(rows) != 0 {
			next := rows[0]
			if next.first.BitLen() != r.first.BitLen() ||
				(r.last.Less(next.first) && r.last.Next() != next.first) {
				break
			}
			if r.last.Less(next.last) {
				r.last = next.last
			}
			rows = rows[1:]
		}
		out = r.cover(out)
	}
	return out
}

func (r interval) cover(out []netip.Prefix) []netip.Prefix {
	for {
		addr := r.first.As16()
		free := 0
		for i := 15; free < r.first.BitLen(); i-- {
			free += bits.TrailingZeros8(addr[i])
			if addr[i] != 0 {
				break
			}
		}
		// Take the largest aligned block that fits before the endpoint.
		p := netip.PrefixFrom(r.first, r.first.BitLen()-free)
		for r.last.Less(Last(p)) {
			p = netip.PrefixFrom(r.first, p.Bits()+1)
		}
		out = append(out, p)
		end := Last(p)
		if end == r.last {
			return out
		}
		r.first = end.Next()
	}
}
