// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net/netip"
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
		frame := raw[4 : 4+n]
		if tc.v6 {
			// Only fragment zero traverses the extensions after Fragment.
			d.check(t, opWalk, frame, 0, walkPayload(frame[6], frame[40:]))
		}
		forwarded[i] = relayForward(t, d, frame)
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

// The sender reply already matched the Go wire image. Change one field
// of a noninitial fragment without changing its length or walkability.
func relayCheckIdentity(t *testing.T, d driver, tc fragmentCase, frames [4][]byte, whole []byte) {
	t.Helper()
	at := 40 + tc.repeated.length()
	second := frames[1]
	// Next Header can differ even after a variable-length routing prefix.
	changed := bytes.Clone(second)
	changed[at] ^= 1
	d.check(t, opWalk, changed, 0, walkPayload(changed[6], changed[40:]))
	d.check(t, opReassemble, fragmentFrames(frames[0], changed, frames[2], frames[3]), 0, whole)
	d.check(t, opReassemble, fragmentFrames(changed, frames[2], frames[3], frames[0]), 0, whole)
	for _, pos := range []int{8, 24, at + 4, at + 2} {
		bad := bytes.Clone(second)
		if pos == at+2 {
			// Move the second span into the first by one offset unit.
			word := binary.BigEndian.Uint16(bad[pos:])
			binary.BigEndian.PutUint16(bad[pos:], word-8)
		} else {
			bad[pos] ^= 1 // source, destination or ID
		}
		d.check(t, opWalk, bad, 0, walkPayload(bad[6], bad[40:]))
		frames[1] = bad
		d.check(t, opReassemble, fragmentFrames(frames[:]...), 1, nil)
	}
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
						if tc.v6 && hops == 64 && code == 0 {
							relayCheckIdentity(t, d, tc, pieces, whole)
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

	// The fixtures exercise structural extents and noncanonical ordering.
	// AH authentication and routing policy are outside the test.
	hop, dest := chain6{{0, 8}}, chain6{{60, 8}}
	for _, test := range []struct {
		name          string
		before, after chain6
		proto         byte
		size          int
	}{
		{"extensions-UDP", hop, dest, 17, 8},
		{"extensions-ICMPv6", hop, dest, 58, 8},
		{"extensions-UDP-Lite", hop, dest, 136, 8},
		{"extensions-SCTP", hop, dest, 132, 12},
		{"extensions-TCP", hop, dest, 6, 24},
		{"extensions-DCCP", hop, dest, 33, 28},
		{"extensions-DCCP-Listen", hop, dest, 33, 20},
		{"direct-TCP", nil, nil, 6, 24},
		{"direct-SCTP", nil, nil, 132, 12},
		{"dest-routing", chain6{{60, 16}, {43, 24}}, dest, 6, 60},
		{"hop-routing", chain6{{0, 16}, {43, 8}}, chain6{{51, 16}, {60, 16}}, 132, 12},
		{"seven-mixed", chain6{{0, 8}, {60, 16}, {51, 16}, {43, 24}},
			chain6{{51, 32}, {60, 8}, {60, 16}}, 6, 20},
		{"seven-before", chain6{{0, 16}, {60, 8}, {43, 24}, {60, 24}, {51, 16}, {60, 8}, {43, 8}},
			nil, 6, 32},
		{"seven-after", nil, chain6{{51, 16}, {60, 8}, {60, 16}, {51, 24}, {60, 24}, {51, 32}, {60, 8}},
			17, 8},
	} {
		next, suffix := test.after.encode(test.proto)
		room := len(suffix) + (test.size+7)/8*8
		body := data(3*room + 1)
		copy(body, suffix)
		h := body[len(suffix):]
		clear(h[:test.size])
		switch test.proto {
		case 17:
			binary.BigEndian.PutUint16(h[4:], uint16(len(h)))
		case 6:
			h[12] = byte(test.size/4) << 4
		case 33:
			h[4], h[8] = byte(test.size/4), 5 // Data, extended sequence number
			if test.name == "extensions-DCCP-Listen" {
				h[8] = 0x15 // Listen, extended sequence number
			}
		}
		tc := fragmentCase{
			v6: true, repeated: test.before, proto: next,
			mtu: 48 + test.before.length() + room, id: 0xfedc1234,
		}
		run("IPv6-"+test.name, tc, body)
		t.Run("boundary-"+test.name, func(t *testing.T) {
			// One byte less rounds the first span below the required
			// header length. Check rejection at both endpoints.
			tc.mtu--
			in, _, bad := tc.referencePayload(body)
			d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), 1, nil)
			for i, p := range bad {
				bad[i] = relayForward(t, d, p)
			}
			d.check(t, opReassemble, fragmentFrames(bad...), 1, nil)
			slices.Reverse(bad)
			d.check(t, opReassemble, fragmentFrames(bad...), 1, nil)

			// A single spare byte can change the final span.
			tc.mtu += 2
			in, out, parts := tc.referencePayload(body)
			raw := relayReply(t, d, opFragment, fragmentRequest(tc.mtu, tc.id, in), fragmentFrames(parts...))
			d.check(t, opReassemble, raw, 0, out)
		})
	}
}

// Feed the explicit bytes of datagram/proofs/SourceWitness.antt to
// the compiled sender and both forwarding paths. The mathematical
// witness starts from Split, so test that this split really occurs.
func TestDriverIPv6SourceWitness(t *testing.T) {
	d := startDriver(t)
	tc := fragmentCase{
		v6: true, repeated: chain6{{0, 8}, {43, 8}}, proto: 60, mtu: 80, id: 0x12345678,
	}
	body := []byte{
		17, 0, 1, 4, 0, 0, 0, 0,
		48, 57, 0, 53, 0, 17, 90, 213,
		1, 2, 3, 4, 5, 6, 7, 8, 9,
	}
	in, _, parts := tc.referencePayload(body)
	dst := netip.MustParseAddr("2001:db8::2")
	if len(in) != 81 || len(parts) != 2 || len(parts[0]) != 80 || len(parts[1]) != 73 {
		t.Fatal("unexpected split for the source witness")
	}
	for _, hops := range []byte{0, 1, 64} {
		for _, p := range [][]byte{in, parts[0], parts[1]} {
			p[1], p[7] = 0x20, hops
			copy(p[24:40], dst.AsSlice())
		}
		d.check(t, opFragment, fragmentRequest(79, tc.id, in), 1, nil)
		raw := relayReply(t, d, opFragment, fragmentRequest(tc.mtu, tc.id, in), fragmentFrames(parts...))
		first, last := raw[4:84], raw[88:]
		restored := relayReply(t, d, opReassemble, fragmentFrames(last, first), in)
		whole := relayForward(t, d, restored)
		a, b := relayForward(t, d, first), relayForward(t, d, last)
		if hops == 64 {
			whole[1], b[1] = 0x30, 0x30
			d.check(t, opReassemble, fragmentFrames(b, a), 0, whole)
		}
	}
}

func TestDriverIPv6ChainBudget(t *testing.T) {
	d := startDriver(t)
	// Eight headers fit the general walk. A source split needs one slot
	// left for Fragment, so the resulting nine-header chain must fail.
	next, suffix := (chain6{{51, 16}, {60, 8}, {60, 16}, {51, 24}, {60, 8}}).encode(253)
	tc := fragmentCase{
		v6: true, repeated: chain6{{0, 8}, {60, 16}, {43, 24}}, proto: next, id: 0x10203040,
	}
	tc.mtu = 48 + tc.repeated.length() + len(suffix)
	body := append(suffix, make([]byte, len(suffix))...)
	in, _, parts := tc.referencePayload(body)
	d.check(t, opWalk, in, 0, walkPayload(in[6], in[40:]))
	d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), 1, nil)
	d.check(t, opWalk, parts[0], 1, nil)
	d.check(t, opWalk, parts[1], 0, walkPayload(parts[1][6], parts[1][40:]))
	d.check(t, opReassemble, fragmentFrames(parts...), 1, nil)
}
