// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"strconv"
)

// Network-order address followed by a single prefix length. The first rows
// constitute the table. Only the LPM workload has additional query rows.
type workload struct {
	op, shape string
	width, n  int
}

func (w workload) name() string {
	return w.op + "-v" + strconv.Itoa(w.family()) + "-" + w.shape + "-" + strconv.Itoa(w.n)
}

func (w workload) family() int {
	if w.width == 4 {
		return 4
	}
	return 6
}

func (w workload) operations() int {
	switch w.op {
	case "aggregate":
		return 1
	case "lpm", "radix":
		// At least four hits and four misses (or default hits) per batch.
		return max(8, 1_000_000/w.n)
	case "contains", "overlaps", "intersection":
		return w.n / 2
	}
	return w.n
}

func matrix(quick bool) []workload {
	sizes := []int{1_000, 10_000, 100_000, 1_000_000}
	rows := 32_768
	if quick {
		rows, sizes = 1024, sizes[:1]
	}
	var out []workload
	for _, width := range []int{4, 16} {
		for _, op := range []string{"parse", "format", "binary", "mask", "contains", "overlaps", "intersection"} {
			out = append(out, workload{op, "all-lengths", width, rows})
		}
		for _, n := range sizes {
			out = append(out, workload{"aggregate", "siblings", width, n},
				workload{"lpm", "uniform", width, n}, workload{"lpm", "nested", width, n},
				workload{"radix", "uniform", width, n}, workload{"radix", "nested", width, n})
		}
	}
	return out
}

func (w workload) fixture() []byte {
	rng := rand.New(rand.NewPCG(0x10203, uint64(w.width)))
	stride, bits := w.width+1, w.width*8
	rows := w.n
	if w.op == "lpm" || w.op == "radix" {
		rows += w.operations()
	}
	wire := make([]byte, stride*rows)
	for i := range rows {
		offset := i * stride
		addr := wire[offset : offset+w.width]
		for j := 0; j < w.width; j += 4 {
			binary.BigEndian.PutUint32(addr[j:], rng.Uint32())
		}
		plen := bits
		addr[0] &= 127
		switch w.shape {
		case "all-lengths":
			plen = (i / 2) % (bits + 1)
			if i%4 == 1 {
				copy(addr, wire[offset-stride:offset-1])
			} else if i%4 == 3 {
				addr[0] |= 128
			}
		case "siblings":
			if i%4 != 0 {
				copy(addr, wire[offset-stride:offset-1])
			}
			switch i % 4 {
			case 0:
				addr[w.width-1] &= 0xfc
			case 1:
				addr[w.width-1] |= 1
			case 2, 3:
				addr[w.width-1] |= 2
				plen--
			}
		case "uniform", "nested":
			if i >= w.n {
				if (i-w.n)%2 == 0 {
					k := stride * rng.IntN(w.n)
					copy(addr, wire[k:k+w.width])
				} else {
					addr[0] |= 128
				}
			} else if w.shape == "nested" {
				if i <= bits {
					// One chain from the default through every prefix length.
					clear(addr)
					plen = i
				} else {
					plen = bits - rng.IntN(9)
				}
			}
		}
		wire[offset+w.width] = byte(plen)
	}
	return wire
}

func decode(wire []byte, width int) []netip.Prefix {
	rows := make([]netip.Prefix, 0, len(wire)/(width+1))
	for len(wire) > 0 {
		addr, ok := netip.AddrFromSlice(wire[:width])
		p := netip.PrefixFrom(addr, int(wire[width]))
		if !ok || !p.IsValid() {
			panic("invalid benchmark row")
		}
		rows = append(rows, p)
		wire = wire[width+1:]
	}
	return rows
}
