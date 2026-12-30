// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"testing"
)

var addressCases = []string{
	"0.0.0.0", "127.0.0.1", "192.0.2.17", "255.255.255.255",
	"::", "::1", "FFFF:ffff:FFFF:ffff:FFFF:ffff:FFFF:ffff",
	"2001:0DB8:0:0:1:0:0:1", "2001:db8:0:1:2:3:4:5", "2001:db8:1:2:3:4:5::",
	"::192.0.2.1", "::FFFF:192.0.2.1", "::ffff:c000:201", "2001:db8::192.0.2.1",
	"", ".", "1.2.3", "01.2.3.4", "1.2.3.256", "0xff.0.0.1", "1.2.3.4:80",
	"::ffff:192.000.2.1", "1::2::3", "1:2:3:4:5:6:7:8::", "1:2:3:4:5:6:7", ":::",
	"1:2:3:4:5:6:7:192.0.2.1", "10000::", "[::1]", "fe80::1%eth0", "::1%1", "::%",
	" 10.1.2.3", "10.1.2.3 ", "::\n", "::\x00", "\xff", "１２７.0.0.1",
}

var prefixCases = []string{
	"0.0.0.0/0", "192.0.2.17/24", "255.255.255.255/32", "2001:0DB8::a/65",
	"::ffff:192.0.2.1/120", "::FFFF:C000:201/95", "::/0", "::1/128",
	"", "/", "/0", "0.0.0.0", "1.2.3.4/33", "::1/129", "0.0.0.0/0000",
	"fe80::1%eth0/64", "::1/00", "::1/01", "::1/-1", "::1/+1", "::1/", "::1/128/0",
	"::1/256", "0.0.0.0/4294967296", "192.0.2.0/255.255.255.0", "::1/1\x00",
}

func TestDriverText(t *testing.T) {
	d := startDriver(t)
	for _, s := range addressCases {
		d.address(t, s)
	}
	for _, s := range prefixCases {
		d.prefix(t, s)
	}
	// Exercise every placement of zero groups, including tied runs.
	for pattern := 0; pattern < 256; pattern++ {
		var b [16]byte
		for i, n := range []uint16{1, 15, 16, 255, 256, 4095, 4096, 65535} {
			if pattern&(1<<i) == 0 {
				binary.BigEndian.PutUint16(b[2*i:], n)
			}
		}
		d.address(t, netip.AddrFrom16(b).StringExpanded())
	}
}

func TestDriverMalformed(t *testing.T) {
	d := startDriver(t)
	for _, n := range []int{0, 1, 3, 5, 15, 17, 255} {
		d.check(t, fromOctets, make([]byte, n), 1, nil)
	}
	for _, p := range prefixes("192.0.2.17/24", "2001:db8::1/64") {
		addr, prefix := addrBytes(p.Addr()), prefixBytes(p)
		for op, input := range map[byte][]byte{
			formatAddr:   addr,
			formatPrefix: prefix,
			boundaries:   prefix,
			contains:     append(prefixBytes(p), addr...),
			relations:    append(prefixBytes(p), prefix...),
			aggregate:    prefix,
			lookup:       append(addrBytes(p.Addr()), prefix...),
		} {
			d.check(t, op, input[:len(input)-1], 1, nil)
			d.check(t, op, append(input, 0), 1, nil)
		}
		for _, n := range []byte{byte(p.Addr().BitLen() + 1), 255} {
			invalid := append(addr, n)
			d.check(t, boundaries, invalid, 1, nil)
			d.check(t, aggregate, append(prefixBytes(p), invalid...), 1, nil)
			d.check(t, lookup, append(append(addrBytes(p.Addr()), prefix...), invalid...), 1, nil)
		}
	}
	d.check(t, formatAddr, []byte{5, 0, 0, 0, 0}, 1, nil)
	d.check(t, 255, nil, 1, nil)
	d.address(t, "::1")
}

func TestDriverLengths(t *testing.T) {
	d := startDriver(t)
	for _, s := range []string{"192.0.2.17", "2001:db8:1122:3344:5566:7788:99aa:bbcc", "::ffff:192.0.2.17"} {
		a := netip.MustParseAddr(s)
		var chain []netip.Prefix
		for n := 0; n <= a.BitLen(); n++ {
			p := netip.PrefixFrom(a, n)
			d.prefix(t, p.String())
			first, last := p.Masked().Addr(), Last(p)
			for _, q := range []netip.Addr{a, first, last, first.Prev(), last.Next()} {
				if q.IsValid() {
					d.membership(t, p, q)
				}
			}
			d.pair(t, p, p.Masked())
			if n > 0 {
				d.pair(t, p, chain[n-1])
			}
			chain = append(chain, p)
		}
		d.table(t, chain, a)
	}
}

func TestDriverTables(t *testing.T) {
	d := startDriver(t)
	v4 := netip.MustParseAddr("192.0.2.17")
	mapped := netip.MustParseAddr("::ffff:192.0.2.17")
	for _, table := range [][]netip.Prefix{
		nil,
		prefixes("192.0.2.0/24"),
		prefixes("::ffff:192.0.2.0/120"),
		prefixes("::/0", "0.0.0.0/0", "192.0.2.10/24", "192.0.2.17/24", "::ffff:192.0.2.1/120"),
		prefixes("0.0.0.0/1", "8000::/1", "128.0.0.0/1", "::/1"),
		prefixes("192.0.2.16/31", "192.0.2.18/31", "192.0.2.20/30", "192.0.2.16/31"),
	} {
		for _, a := range []netip.Addr{v4, mapped} {
			d.table(t, table, a)
			for _, p := range table {
				d.membership(t, p, a)
				d.pair(t, p, netip.PrefixFrom(a, a.BitLen()))
			}
		}
	}
	for _, block := range prefixes("192.0.2.0/24", "2001:db8::/120") {
		var table []netip.Prefix
		for a := Last(block); block.Contains(a); a = a.Prev() {
			table = append(table, netip.PrefixFrom(a, a.BitLen()))
		}
		d.table(t, table, block.Addr())
	}
}

func TestDriverProperties(t *testing.T) {
	d := startDriver(t)
	rng := rand.New(rand.NewPCG(791, 4291))
	for i := 0; i < 512; i++ {
		var b [16]byte
		binary.BigEndian.PutUint64(b[:8], rng.Uint64())
		binary.BigEndian.PutUint64(b[8:], rng.Uint64())
		addr := netip.AddrFrom16(b)
		if i%2 == 0 {
			addr = netip.AddrFrom4([4]byte(b[:4]))
		}
		d.address(t, addr.String())
		p := netip.PrefixFrom(addr, rng.IntN(addr.BitLen()+1))
		d.prefix(t, p.String())
		table := []netip.Prefix{p}
		for j := 0; j < 16; j++ {
			other := addr
			if j%4 != 0 {
				other = netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, rng.Uint32())))
				if j%2 == 0 {
					other = netip.AddrFrom16(other.As16())
				}
			}
			q := netip.PrefixFrom(other, rng.IntN(other.BitLen()+1))
			table = append(table, q)
			if j < 4 {
				d.membership(t, p, other)
				d.pair(t, p, q)
			}
		}
		rng.Shuffle(len(table), func(i, j int) { table[i], table[j] = table[j], table[i] })
		d.table(t, table, addr)
	}
}

func TestDriverRadixTerminals(t *testing.T) {
	d := startDriver(t)
	for _, addr := range []netip.Addr{netip.MustParseAddr("192.0.2.11"), netip.MustParseAddr("::ffff:192.0.2.11"), netip.MustParseAddr("2001:db8::1")} {
		host := netip.PrefixFrom(addr, addr.BitLen())
		var rows []netip.Prefix
		for i := 0; i < 5*addr.BitLen()+8; i++ {
			rows = append(rows, host)
		}
		for n := addr.BitLen() - 1; n >= 0; n-- {
			p := netip.PrefixFrom(addr, n)
			rows = append(rows, p, p.Masked())
		}
		for i := 0; i < 32; i++ {
			rows = append(rows, netip.PrefixFrom(addr, 0))
		}
		for _, query := range []netip.Addr{addr, addr.Next(), addr.Prev(), addr.Unmap(), addr.Next().Unmap(), netip.IPv6Unspecified(), netip.IPv4Unspecified()} {
			d.table(t, rows, query)
		}
	}
}
