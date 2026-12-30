// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"testing"
)

// Tap the actual reply for the next operation. The copy of d shares the
// driver's stream. check still verifies the entire reply against Go.
func relayReply(t *testing.T, d driver, op byte, request, want []byte) []byte {
	t.Helper()
	var reply bytes.Buffer
	d.out = io.NopCloser(io.TeeReader(d.out, &reply))
	d.check(t, op, request, 0, want)
	return reply.Bytes()[5:] // skip status and big-endian reply length
}

// Nonzero DSCP and flow-label bits surround the fields under test.
func relayHeader(p []byte, hops, code byte) {
	if p[0]>>4 == 4 {
		p[1], p[8] = 0xb4|code, hops
		refreshIPv4Checksum(p)
	} else {
		p[0], p[1], p[2], p[3], p[7] = 0x6a, 0xc5|code<<4, 0x9e, 0x73, hops
	}
}

func relayForward(t *testing.T, d driver, p []byte) []byte {
	t.Helper()
	n, at := headerLength(p), 7
	if p[0]>>4 == 4 {
		at = 8
	}
	if n == 0 || at == 8 && wireChecksum(p[:n]) != 0 {
		t.Fatal("invalid forwarding fixture")
	}
	if p[at] <= 1 {
		d.check(t, opForward, p, 1, nil)
		return nil
	}
	want := bytes.Clone(p)
	want[at]--
	if at == 8 {
		refreshIPv4Checksum(want)
	}
	return relayReply(t, d, opForward, p, want)
}

// Use the same sender bytes on both paths. Forward the reassembled packet
// as the baseline and also check the original packet after ID assignment.
func relayPath(t *testing.T, d driver, tc fragmentCase, payload []byte, hops, code byte) ([]byte, [4][]byte) {
	t.Helper()
	in, out, pieces := tc.referencePayload(payload)
	if len(pieces) != 4 || len(in) <= tc.mtu {
		t.Fatal("expected four fragments")
	}
	if !tc.v6 {
		binary.BigEndian.PutUint16(in[4:], 0xa55a)
	}
	relayHeader(in, hops, code)
	for _, p := range pieces {
		relayHeader(p, hops, code)
	}
	raw := relayReply(t, d, opFragment, fragmentRequest(tc.mtu, tc.id, in), fragmentFrames(pieces...))
	relayHeader(out, hops, code)
	restored := relayReply(t, d, opReassemble, raw, out)
	baseline := relayForward(t, d, restored)
	var forwarded [4][]byte
	for i := range forwarded {
		n := binary.BigEndian.Uint32(raw)
		forwarded[i] = relayForward(t, d, raw[4:4+n])
		raw = raw[4+n:]
	}
	whole := relayForward(t, d, in)
	if hops > 1 {
		if !tc.v6 {
			binary.BigEndian.PutUint16(whole[4:], uint16(tc.id))
			refreshIPv4Checksum(whole)
		}
		relayHeader(out, hops-1, code)
		if !bytes.Equal(whole, out) {
			t.Fatal("forwarded datagram differs from Go after ID assignment")
		}
	}
	if !bytes.Equal(whole, baseline) {
		t.Fatal("forwarding the restored batch differs from forwarding the original with the assigned ID")
	}
	return baseline, forwarded
}

// Apply network marks after the hop, including to noninitial fragments.
// In the negative cases a proper subset of Not-ECT becomes ECN-capable.
func relayBatch(t *testing.T, d driver, pieces [4][]byte, mask int, mark byte, want []byte) {
	t.Helper()
	for i, piece := range pieces {
		if mask&(1<<i) == 0 {
			continue
		}
		p := bytes.Clone(piece)
		if p[0]>>4 == 4 {
			p[1] |= mark
			refreshIPv4Checksum(p)
		} else {
			p[1] |= mark << 4
		}
		pieces[i] = p
	}
	// All 24 permutations. The first three distinct indices determine
	// the fourth because the four indices sum to six.
	for i := range pieces {
		for j := range pieces {
			for k := range pieces {
				if i != j && i != k && j != k {
					raw := fragmentFrames(pieces[i], pieces[j], pieces[k], pieces[6-i-j-k])
					d.check(t, opReassemble, raw, flag(want == nil), want)
				}
			}
		}
	}
}

func TestDriverFragmentRelay(t *testing.T) {
	d := startDriver(t)
	run := func(name string, tc fragmentCase, payload []byte) {
		t.Run(name, func(t *testing.T) {
			for _, hops := range []byte{0, 1, 2, 64, 255} {
				for code := range byte(4) {
					t.Run(fmt.Sprintf("hops%d-ecn%d", hops, code), func(t *testing.T) {
						whole, pieces := relayPath(t, d, tc, payload, hops, code)
						if hops <= 1 {
							return // whole and every fragment expired
						}
						relayBatch(t, d, pieces, 0, 0, whole)
						switch code {
						case 1, 2: // ECT(1), ECT(0)
							ce := bytes.Clone(whole)
							relayHeader(ce, hops-1, 3)
							for mask := 1; mask <= 15; mask++ {
								relayBatch(t, d, pieces, mask, 3, ce)
							}
						case 0:
							for mask := 1; mask < 15; mask++ {
								for _, mark := range []byte{1, 2, 3} {
									relayBatch(t, d, pieces, mask, mark, nil)
								}
							}
						}
					})
				}
			}
			if tc.hop {
				// One byte less forces the first span below the complete
				// transport header. Check rejection at both endpoints.
				tc.mtu--
				in, _, bad := tc.referencePayload(payload)
				d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), 1, nil)
				for i, p := range bad {
					bad[i] = relayForward(t, d, p)
				}
				d.check(t, opReassemble, fragmentFrames(bad...), 1, nil)
				slices.Reverse(bad)
				d.check(t, opReassemble, fragmentFrames(bad...), 1, nil)
			}
		})
	}
	data := func(size int) []byte {
		p := make([]byte, size)
		for i := range p {
			p[i] = byte(i*137 + i/256)
		}
		return p
	}
	run("IPv4-opaque", fragmentCase{proto: 253, mtu: 68, id: 0}, data(149))
	udp := data(113)
	binary.BigEndian.PutUint16(udp[4:], uint16(len(udp)))
	run("IPv4-options-UDP", fragmentCase{proto: 17, mtu: 68, id: 65535,
		first:  []byte{0x94, 4, 0, 0, 7, 3, 4, 1, 0x9e, 3, 42, 0},
		copied: []byte{0x94, 4, 0, 0, 0x9e, 3, 42, 0}}, udp)
	run("IPv6-opaque", fragmentCase{v6: true, proto: 254, mtu: 1280, id: 0xffffffff}, data(3697))

	// Hop-by-Hop precedes Fragment. Destination Options and the upper
	// header follow it and must both fit in the first aligned span.
	// Only header extents are in scope, including TCP and DCCP options.
	for _, upper := range []struct {
		name  string
		proto byte
		size  int
	}{
		{"UDP", 17, 8}, {"ICMPv6", 58, 8}, {"UDP-Lite", 136, 8},
		{"SCTP", 132, 12}, {"TCP", 6, 24}, {"DCCP", 33, 28},
	} {
		room := 8 + (upper.size+7)/8*8
		body := data(3*room + 1)
		copy(body, []byte{upper.proto, 0, 1, 4, 0, 0, 0, 0})
		h := body[8:]
		clear(h[:upper.size])
		switch upper.proto {
		case 17:
			binary.BigEndian.PutUint16(h[4:], uint16(len(h)))
		case 6:
			h[12] = byte(upper.size/4) << 4
		case 33:
			h[4], h[8] = byte(upper.size/4), 5 // Data, extended sequence number
		}
		run("IPv6-extensions-"+upper.name, fragmentCase{
			v6: true, hop: true, proto: 60, mtu: 56 + room, id: 0xfedc1234,
		}, body)
	}
}
