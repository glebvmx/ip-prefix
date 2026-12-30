// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"net/netip"
	"testing"
)

// Make arbitrary input a valid prefix table, using the same bytes as the
// binary seed format where possible. This keeps mutated cases exercising
// membership, aggregation and lookup after the first malformed length.
func fuzzTable(raw []byte) []netip.Prefix {
	var out []netip.Prefix
	for len(raw) != 0 {
		n := 4
		if raw[0]&2 != 0 {
			n = 16
		}
		raw = raw[1:]
		var b [16]byte
		k := copy(b[:n], raw)
		raw = raw[k:]
		a, _ := netip.AddrFromSlice(b[:n])
		length := a.BitLen()
		if len(raw) != 0 {
			length = int(raw[0]) % (length + 1)
			raw = raw[1:]
		}
		out = append(out, netip.PrefixFrom(a, length))
	}
	return out
}

func FuzzDriver(f *testing.F) {
	d := startDriver(f)
	for _, s := range addressCases {
		f.Add(byte(0), []byte(s))
	}
	for _, s := range prefixCases {
		f.Add(byte(1), []byte(s))
	}
	for _, n := range []int{0, 3, 4, 5, 15, 16, 17} {
		f.Add(byte(2), make([]byte, n))
	}
	for _, table := range [][]netip.Prefix{
		nil,
		prefixes("192.0.2.17/24", "192.0.2.128/25", "192.0.2.0/25"),
		prefixes("::ffff:192.0.2.17/96", "0.0.0.0/0", "::/0", "::ffff:192.0.2.17/128"),
		prefixes("2001:db8::/65", "2001:db8:0:0:8000::/65", "::1/128"),
	} {
		f.Add(byte(3), tableBytes(table))
	}
	f.Fuzz(func(t *testing.T, kind byte, raw []byte) {
		if len(raw) > 1024 {
			return
		}
		switch kind % 4 {
		case 0:
			d.address(t, string(raw))
		case 1:
			d.prefix(t, string(raw))
		case 2:
			if a, ok := netip.AddrFromSlice(raw); ok {
				d.check(t, fromOctets, raw, 0, addrBytes(a))
				d.address(t, a.String())
			} else {
				d.check(t, fromOctets, raw, 1, nil)
			}
		case 3:
			table := fuzzTable(raw)
			a := netip.IPv6Unspecified()
			if len(table) > 0 {
				a = table[0].Addr()
				d.bounds(t, table[0])
			}
			if len(table) > 1 {
				d.pair(t, table[0], table[1])
				d.membership(t, table[1], a)
				d.table(t, table[1:], a)
			}
			d.table(t, table, a)
		}
	})
}
