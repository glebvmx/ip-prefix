// SPDX-License-Identifier: Apache-2.0
package main

import (
	"net/netip"
	"testing"

	"github.com/glebvmx/rattler-ip/oracle"
)

// Experimental shape model, confined to the benchmark test binary. Lookups
// always recheck candidate prefixes and choose the original row on ties.
type bucketNode struct {
	depth int
	rows  []indexedPrefix
	edge  [2]*bucketNode
}

type indexedPrefix struct {
	index int
	p     netip.Prefix
}

func bit(a netip.Addr, d int) int {
	if d >= a.BitLen() {
		return 0
	}
	octets := a.As16()
	if a.Is4() {
		d += 96
	}
	return int(octets[d/8] >> (7 - d%8) & 1)
}

func model(table []netip.Prefix) *bucketNode {
	root := new(bucketNode)
row:
	for i, p := range table {
		node := root
		for {
			terminal := node.depth >= p.Bits()
			if terminal {
				for _, e := range node.rows {
					if e.p.Bits() == p.Bits() && e.p.Contains(p.Addr()) {
						continue row
					}
				}
			}
			if terminal || (len(node.rows) < 4 && node.edge == [2]*bucketNode{}) {
				if len(node.rows) == 0 {
					node.rows = make([]indexedPrefix, 0, 4)
				}
				node.rows = append(node.rows, indexedPrefix{i, p})
				break
			}
			b := bit(p.Addr(), node.depth)
			if node.edge[b] == nil {
				node.edge[b] = &bucketNode{depth: node.depth + 1}
			}
			node = node.edge[b]
		}
	}
	return root
}

// Pack unary chains bottom up. Retain the deepest split position. Both
// ancestor and child rows are still tested, including on a skipped-bit miss.
func (n *bucketNode) pack() {
	if n == nil {
		return
	}
	a, b := n.edge[0], n.edge[1]
	a.pack()
	b.pack()
	if (a == nil) == (b == nil) {
		return
	}
	if a == nil {
		a = b
	}
	if len(n.rows)+len(a.rows) > 8 {
		return
	}
	n.rows = append(n.rows, a.rows...)
	n.depth, n.edge = a.depth, a.edge
}

func (n *bucketNode) lookup(x netip.Addr) int {
	best, bits := -1, -1
	for ; n != nil; n = n.edge[bit(x, n.depth)] {
		for _, e := range n.rows {
			if e.p.Contains(x) && (e.p.Bits() > bits || e.p.Bits() == bits && e.index < best) {
				best, bits = e.index, e.p.Bits()
			}
		}
	}
	return best
}

type shape struct {
	nodes, unary, large, rows int
}

func (s *shape) count(n *bucketNode) {
	if n == nil {
		return
	}
	if len(n.rows) < 1 || len(n.rows) > 8 {
		panic("invalid bucket")
	}
	s.nodes++
	s.rows += len(n.rows)
	if (n.edge[0] == nil) != (n.edge[1] == nil) {
		s.unary++
	}
	if len(n.rows) > 4 {
		s.large++
	}
	s.count(n.edge[0])
	s.count(n.edge[1])
}

// Estimated payload for the Rattler layout, including root and Vec slack.
// One 4-entry buffer per non-empty node, growing to 8 for larger buckets.
func (s shape) storage(node, record int) int {
	return node*s.nodes + 4*record*(s.nodes+s.large)
}

func TestPackPreservesWinners(t *testing.T) {
	table := []netip.Prefix{
		netip.MustParsePrefix("::/0"), netip.MustParsePrefix("0.0.0.0/0"),
		netip.MustParsePrefix("::ffff:192.0.2.17/120"), netip.MustParsePrefix("192.0.2.17/24"),
	}
	for i := 0; i < 256; i++ {
		table = append(table, netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 0, 2, byte(i)}), 32))
	}
	table = append(table, table[5], table[3], netip.MustParsePrefix("192.0.2.18/24"))
	n := model(table)
	var before, after shape
	before.count(n)
	n.pack()
	after.count(n)
	if before.rows != after.rows || before.nodes <= after.nodes {
		t.Fatal("unexpected packing", before, after)
	}
	for _, p := range table {
		for _, a := range []netip.Addr{p.Addr(), p.Addr().Prev(), p.Addr().Next()} {
			if a.IsValid() && n.lookup(a) != oracle.LPM(table, a) {
				t.Fatalf("wrong winner for %v", a)
			}
		}
	}
}
