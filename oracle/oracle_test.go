// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"net"
	"net/netip"
	"slices"
	"testing"
)

func prefixes(text ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(text))
	for i, s := range text {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func TestLast(t *testing.T) {
	for _, s := range []string{"192.0.2.17", "2001:db8:1122:3344:5566:7788:99aa:bbcc", "::ffff:192.0.2.17"} {
		a := netip.MustParseAddr(s)
		for n := 0; n <= a.BitLen(); n++ {
			p := netip.PrefixFrom(a, n)
			end := Last(p)
			if !p.Contains(end) || p.Contains(end.Next()) {
				t.Fatalf("last(%v) = %v", p, end)
			}
		}
	}
}

func TestLPM(t *testing.T) {
	table := prefixes("::/0", "0.0.0.0/0", "192.0.2.65/24", "192.0.2.254/24", "::ffff:192.0.2.16/120", "192.0.2.2/32")
	for s, want := range map[string]int{
		"::1":              0,
		"203.0.113.7":      1,
		"192.0.2.17":       2,
		"::ffff:192.0.2.2": 4,
		"192.0.2.2":        5,
	} {
		a := netip.MustParseAddr(s)
		if got := LPM(table, a); got != want {
			t.Errorf("LPM(%v) = %d, want %d", a, got, want)
		}
		if LPM(nil, a) != -1 {
			t.Errorf("empty table matched %v", a)
		}
	}
}

func TestIntersection(t *testing.T) {
	for _, tc := range []struct {
		a, b, want string
	}{
		{"192.0.2.17/24", "192.0.2.129/25", "192.0.2.128/25"},
		{"::/0", "2001:db8::7/127", "2001:db8::6/127"},
		{"0.0.0.0/0", "::ffff:192.0.2.1/128", ""},
		{"192.0.2.2/31", "192.0.2.1/31", ""},
	} {
		a, b := netip.MustParsePrefix(tc.a), netip.MustParsePrefix(tc.b)
		p, ok := Intersection(a, b)
		q, reverse := Intersection(b, a)
		if ok != (tc.want != "") || ok != reverse || p != q || (ok && p.String() != tc.want) {
			t.Errorf("intersection(%v, %v) = %v %v, reverse = %v %v", a, b, p, ok, q, reverse)
		}
	}
}

func TestAggregate(t *testing.T) {
	for _, tc := range []struct{ input, want []netip.Prefix }{
		{nil, nil},
		{prefixes("0.0.0.0/1", "255.255.255.255/1", "ffff::/1", "::/1"), prefixes("0.0.0.0/0", "::/0")},
		{prefixes("::ffff:192.0.2.1/128", "192.0.2.1/32"), prefixes("192.0.2.1/32", "::ffff:192.0.2.1/128")},
		{prefixes("10.0.0.4/31", "10.0.0.2/31"), prefixes("10.0.0.2/31", "10.0.0.4/31")},
		{prefixes("10.0.0.4/32", "10.0.0.7/31", "10.0.0.3/30", "10.0.0.5/32", "10.0.0.5/32"), prefixes("10.0.0.0/29")},
	} {
		before := slices.Clone(tc.input)
		got := Aggregate(tc.input)
		if !slices.Equal(got, tc.want) || !slices.Equal(tc.input, before) {
			t.Errorf("aggregate(%v) = %v, want %v", before, got, tc.want)
		}
	}
}

func TestCoverSmallDomain(t *testing.T) {
	checkSmallDomain(t, nil)
}

func TestDriverCoverSmallDomain(t *testing.T) {
	d := startDriver(t)
	checkSmallDomain(t, &d)
}

// Exhaust all subsets of eight adjacent host routes for each family. Check
// exact membership, no extras outside the block and no mergeable siblings.
func checkSmallDomain(t *testing.T, d *driver) {
	for _, s := range []string{"192.0.2.0/29", "2001:db8::/125"} {
		block := netip.MustParsePrefix(s)
		for subset := 0; subset < 256; subset++ {
			var table []netip.Prefix
			a := block.Addr()
			for i := 0; i < 8; i++ {
				if subset&(1<<i) != 0 {
					table = append(table, netip.PrefixFrom(a, a.BitLen()))
				}
				a = a.Next()
			}
			if d != nil {
				d.table(t, table, block.Addr())
			}
			out := Aggregate(table)
			for i, p := range out {
				if p != p.Masked() || !block.Contains(p.Addr()) || p.Bits() < block.Bits() {
					t.Fatalf("escaped %v for subset %08b: %v", block, subset, out)
				}
				if i > 0 {
					q := out[i-1]
					parent := netip.PrefixFrom(p.Addr(), p.Bits()-1)
					if !Last(q).Less(p.Addr()) || (q.Bits() == p.Bits() && parent.Contains(q.Addr())) {
						t.Fatalf("redundant prefixes for subset %08b: %v", subset, out)
					}
				}
			}
			a = block.Addr()
			for i := 0; i < 8; i++ {
				if (LPM(out, a) >= 0) != (subset&(1<<i) != 0) {
					t.Fatalf("membership of %v differs for subset %08b: %v", a, subset, out)
				}
				a = a.Next()
			}
		}
	}
}

func mask(p netip.Prefix) netip.Addr {
	a, _ := netip.AddrFromSlice(net.CIDRMask(p.Bits(), p.Addr().BitLen()))
	return a
}
