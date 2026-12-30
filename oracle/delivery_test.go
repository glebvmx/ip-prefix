// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestDriverFragmentDelivery(t *testing.T) {
	d := startDriver(t)
	// Only the two options with the copy bit survive. Their seven bytes
	// need one padding byte. At MTU 68 the first payload has 32 bytes,
	// subsequent full payloads have 40. Protocols 253 and 254 are opaque.
	first := []byte{0x94, 4, 0, 0, 7, 3, 4, 1, 0x9e, 3, 42, 0}
	copied := []byte{0x94, 4, 0, 0, 0x9e, 3, 42, 0}
	for _, tc := range []struct {
		name string
		n    int
		fragmentCase
	}{
		{"IPv4/5", 5, fragmentCase{mtu: 68, size: 185, proto: 253, id: 0, first: first, copied: copied}},
		{"IPv4/6", 6, fragmentCase{mtu: 68, size: 193, proto: 254, id: 0xffff, first: first, copied: copied}},
		{"IPv6/5", 5, fragmentCase{v6: true, mtu: 93, size: 185, proto: 254, id: 0x8e73badc}},
		{"IPv6/6", 6, fragmentCase{v6: true, repeated: chain6{{0, 8}}, mtu: 93, size: 169, proto: 253, id: 0xcafe1234}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, out, parts := tc.reference()
			if len(parts) != tc.n {
				t.Fatalf("got %d fragments, want %d", len(parts), tc.n)
			}
			if !tc.v6 {
				// The supplied ID must replace the source ID even when zero.
				binary.BigEndian.PutUint16(in[4:], 0xa55a)
				refreshIPv4Checksum(in)
			}
			// Establish byte equality of every emitted frame before delivery.
			d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), 0, fragmentFrames(parts...))

			var complete, lost, repeated, replaced int
			var deliver func(int)
			deliver = func(at int) {
				if at < tc.n {
					for i := at; i < tc.n; i++ {
						parts[at], parts[i] = parts[i], parts[at]
						deliver(at + 1)
						parts[at], parts[i] = parts[i], parts[at]
					}
					return
				}
				d.check(t, opReassemble, fragmentFrames(parts...), 0, out)
				complete++
				// Each ordered incomplete batch has one unique extension
				// with the missing fragment last.
				d.check(t, opReassemble, fragmentFrames(parts[:tc.n-1]...), 1, nil)
				lost++
				// Insert a second copy strictly after the first occurrence.
				// This visits each possible single-duplicate batch once,
				// including duplicates arriving after a complete batch.
				for i, part := range parts {
					for j := i + 1; j <= tc.n; j++ {
						batch := slices.Insert(parts[:tc.n:tc.n], j, part)
						d.check(t, opReassemble, fragmentFrames(batch...), 1, nil)
						repeated++
						if j < tc.n {
							// Drop the displaced fragment as well, so the
							// batch has the correct count but still has a gap.
							batch = slices.Delete(batch, j+1, j+2)
							d.check(t, opReassemble, fragmentFrames(batch...), 1, nil)
							replaced++
						}
					}
				}
			}
			deliver(0)
			orders := 120
			if tc.n == 6 {
				orders = 720
			}
			if complete != orders || lost != orders ||
				repeated != orders*tc.n*(tc.n+1)/2 || replaced != orders*tc.n*(tc.n-1)/2 {
				t.Fatalf("unexpected counts: complete=%d lost=%d repeated=%d replaced=%d", complete, lost, repeated, replaced)
			}
		})
	}
}
