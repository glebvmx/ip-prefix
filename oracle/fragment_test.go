// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"testing"
)

const (
	opFragment   byte = 18
	opReassemble byte = 19
)

func fragmentRequest(mtu int, id uint32, datagram []byte) []byte {
	req := binary.BigEndian.AppendUint16(nil, uint16(mtu))
	req = binary.BigEndian.AppendUint32(req, id)
	return append(req, datagram...)
}

func fragmentFrames(packets ...[]byte) []byte {
	var frames []byte
	for _, packet := range packets {
		frames = binary.BigEndian.AppendUint32(frames, uint32(len(packet)))
		frames = append(frames, packet...)
	}
	return frames
}

func refreshIPv4Checksum(packet []byte) {
	clear(packet[10:12])
	binary.BigEndian.PutUint16(packet[10:], wireChecksum(packet[:headerLength(packet)]))
}

type fragmentCase struct {
	v6       bool
	repeated chain6 // IPv6 headers carried by every fragment
	proto    byte   // first protocol in the fragmentable body
	mtu      int
	id       uint32
	size     int
	first    []byte // all IPv4 options
	copied   []byte // expected option bytes on subsequent fragments, including padding
}

// Fixtures specify the split explicitly. Encode each side independently
// without consulting the implementation's walker or its chosen boundary.
type extension6 struct {
	kind byte
	size int
}

type chain6 []extension6

func (c chain6) length() int {
	n := 0
	for _, h := range c {
		n += h.size
	}
	return n
}

func (c chain6) encode(next byte) (byte, []byte) {
	data := make([]byte, c.length())
	end := len(data)
	for i := len(c) - 1; i >= 0; i-- {
		kind, n := c[i].kind, c[i].size
		h := data[end-n : end]
		h[0], h[1] = next, byte(n/8-1)
		switch kind {
		case 0, 60: // PadN consumes the remainder of the header.
			h[2], h[3] = 1, byte(n-4)
		case 43:
			h[2] = 253 // experimental type, no segments left
		case 51:
			h[1] = byte(n/4 - 2)
			binary.BigEndian.PutUint32(h[4:], 0xa1000000+uint32(i))
		default:
			panic("unexpected extension in IPv6 fixture")
		}
		end -= n
		next = kind
	}
	return next, data
}

func (c fragmentCase) packet(next byte, payload []byte) []byte {
	if !c.v6 {
		return encodePacket(v4src, v4dst, 64, next, c.first, payload)
	}
	if len(c.repeated) > 0 {
		first, headers := c.repeated.encode(next)
		next, payload = first, append(headers, payload...)
	}
	return encodePacket(v6src, v6dst, 64, next, nil, payload)
}

// Construct the expected datagrams from fields. No fragment headers or
// offsets are taken from the output of the implementation under test.
func (c fragmentCase) reference() (input, output []byte, parts [][]byte) {
	payload := make([]byte, c.size)
	for i := range payload {
		payload[i] = byte(i*137 + i/256)
	}
	if c.proto == 17 {
		binary.BigEndian.PutUint16(payload[4:], uint16(len(payload)))
	}
	return c.referencePayload(payload)
}

func (c fragmentCase) referencePayload(payload []byte) (input, output []byte, parts [][]byte) {
	input = c.packet(c.proto, payload)
	output = bytes.Clone(input)
	if !c.v6 {
		binary.BigEndian.PutUint16(output[4:], uint16(c.id))
		refreshIPv4Checksum(output)
	}

	for start := 0; start < len(payload); {
		opts := c.first
		if start > 0 {
			opts = c.copied
		}
		room := c.mtu - 20 - len(opts)
		if c.v6 {
			room = c.mtu - 48 - c.repeated.length()
		}
		if room < 8 {
			panic("invalid positive test MTU")
		}
		stop := len(payload)
		if stop-start > room {
			stop = start + room/8*8
		}
		more := stop < len(payload)
		body := payload[start:stop]
		var frame []byte
		if c.v6 {
			h := []byte{c.proto, 0}
			h = binary.BigEndian.AppendUint16(h, uint16(start)|uint16(flag(more)))
			h = binary.BigEndian.AppendUint32(h, c.id)
			frame = c.packet(44, append(h, body...))
		} else {
			frame = encodePacket(v4src, v4dst, 64, c.proto, opts, body)
			binary.BigEndian.PutUint16(frame[4:], uint16(c.id))
			binary.BigEndian.PutUint16(frame[6:], uint16(start/8)|uint16(flag(more))<<13)
			refreshIPv4Checksum(frame)
		}
		parts = append(parts, frame)
		start = stop
	}
	return input, output, parts
}

func TestDriverIPFragments(t *testing.T) {
	d := startDriver(t)
	for _, tc := range []fragmentCase{
		{proto: 17, mtu: 28, size: 9},
		{proto: 253, mtu: 71, id: 0x1234, size: 99},
		{proto: 17, mtu: 68, id: 1, size: 131, first: []byte{1, 1, 0, 0}},
		{proto: 253, mtu: 68, id: 33, size: 135,
			first: []byte{0x94, 4, 0, 0, 7, 3, 4, 0}, copied: []byte{0x94, 4, 0, 0}},
		{proto: 253, mtu: 68, id: 42, size: 141,
			first: []byte{1, 0x9e, 3, 7, 0x94, 4, 0, 0}, copied: []byte{0x9e, 3, 7, 0x94, 4, 0, 0, 0}},
		{proto: 17, mtu: 1500, id: 65535, size: 65515},
		{v6: true, proto: 17, mtu: 56, size: 17},
		{v6: true, proto: 253, mtu: 1280, id: 0x12345678, size: 2465},
		{v6: true, repeated: chain6{{0, 8}}, proto: 17, mtu: 1281, id: 0xfeed9876, size: 2999},
		{v6: true, proto: 253, mtu: 1280, id: 0xffffffff, size: 65535},
	} {
		in, out, parts := tc.reference()
		if len(in) <= tc.mtu || len(parts) < 2 {
			t.Fatal("fixture does not require fragmentation")
		}
		d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), 0, fragmentFrames(parts...))
		// The last piece can arrive first. The original options come from
		// the fragment at offset zero, regardless of arrival order.
		d.check(t, opReassemble, fragmentFrames(parts...), 0, out)
		slices.Reverse(parts)
		d.check(t, opReassemble, fragmentFrames(parts...), 0, out)
		if len(parts) == 3 {
			parts[0], parts[1] = parts[1], parts[0]
			d.check(t, opReassemble, fragmentFrames(parts...), 0, out)
		}
	}
}

func TestDriverFragmentOverlap(t *testing.T) {
	d := startDriver(t)
	for _, tc := range []fragmentCase{
		{proto: 253, mtu: 68, id: 7, size: 73},
		{v6: true, proto: 253, mtu: 96, id: 7, size: 73},
	} {
		family := "IPv4"
		if tc.v6 {
			family = "IPv6"
		}
		t.Run(family, func(t *testing.T) {
			// Both partitions cover the same payload, split at 48 or 56.
			header := tc.mtu - 48
			_, want, short := tc.reference()
			tc.mtu += 8
			_, _, long := tc.reference()
			for _, parts := range [][][]byte{short, long} {
				if len(parts) != 2 {
					t.Fatal("expected two fragments")
				}
				d.check(t, opReassemble, fragmentFrames(parts...), 0, want)
			}
			if !bytes.Equal(long[0][header+48:], short[1][header:header+8]) {
				t.Fatal("expected eight identical overlapping bytes")
			}
			t.Run("identical-duplicate", func(t *testing.T) {
				// Repeat a piece while the other one is still missing.
				a, b := short[0], short[1]
				d.check(t, opReassemble, fragmentFrames(a, a, b), 1, nil)
				d.check(t, opReassemble, fragmentFrames(b, b, a), 1, nil)
			})
			// Mixing the partitions overlaps bytes [48,56) without a hole.
			for _, conflict := range []bool{false, true} {
				t.Run(fmt.Sprintf("partial-conflict-%t", conflict), func(t *testing.T) {
					first, last := long[0], bytes.Clone(short[1])
					if conflict {
						last[header] ^= 1
					}
					d.check(t, opReassemble, fragmentFrames(first, last), 1, nil)
					d.check(t, opReassemble, fragmentFrames(last, first), 1, nil)
				})
			}
		})
	}
}

func TestDriverRejectBadFragments(t *testing.T) {
	d := startDriver(t)
	d.check(t, opReassemble, nil, 1, nil)
	d.check(t, opReassemble, []byte{0xff, 0xff, 0xff, 0xff}, 1, nil)
	d.check(t, opFragment, []byte{0, 40, 0, 0}, 1, nil)
	for _, tc := range []fragmentCase{
		{proto: 17, mtu: 68, id: 7, size: 99},
		{v6: true, proto: 17, mtu: 96, id: 7, size: 99},
	} {
		in, out, parts := tc.reference()
		if len(parts) != 3 {
			t.Fatal("rejection fixture needs exactly three fragments")
		}
		a, b, c := parts[0], parts[1], parts[2]
		frames := fragmentFrames(a, b, c)
		for _, bad := range [][]byte{
			fragmentFrames(a, c), fragmentFrames(a, b), fragmentFrames(b, c),
			fragmentFrames(a, a, b, c), fragmentFrames(a, b, c, c),
			frames[:len(frames)-1], append(bytes.Clone(frames), 0),
		} {
			d.check(t, opReassemble, bad, 1, nil)
		}

		id, src, dst, proto, offset, smallMTU := 4, 12, 16, 9, 6, 27
		if tc.v6 {
			id, src, dst, proto, offset, smallMTU = 44, 8, 24, 40, 42, 55
		}
		d.check(t, opFragment, fragmentRequest(smallMTU, tc.id, in), 1, nil)
		for _, field := range []int{id, src, dst, proto, offset} {
			foreign := bytes.Clone(b)
			if field == offset {
				// The second span starts eight bytes before the first one ends.
				n := binary.BigEndian.Uint16(b[offset:])
				if tc.v6 {
					n -= 8
				} else {
					n--
				}
				binary.BigEndian.PutUint16(foreign[offset:], n)
			} else {
				foreign[field] ^= 1
			}
			if tc.v6 && field == proto {
				// RFC 8200 §4.5 uses the Next Header from offset zero only.
				d.check(t, opReassemble, fragmentFrames(a, foreign, c), 0, out)
				d.check(t, opReassemble, fragmentFrames(foreign, c, a), 0, out)
				continue
			}
			if !tc.v6 {
				refreshIPv4Checksum(foreign)
			}
			d.check(t, opReassemble, fragmentFrames(a, foreign, c), 1, nil)
		}
		if !tc.v6 {
			d.check(t, opFragment, fragmentRequest(tc.mtu, 65536, in), 1, nil)
			df := bytes.Clone(in)
			df[6] |= 0x40
			refreshIPv4Checksum(df)
			d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, df), 1, nil)
			in[10] ^= 1
			d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), 1, nil)
			b[10] ^= 1
			d.check(t, opReassemble, fragmentFrames(a, b, c), 1, nil)
		}
	}
}

// Keep every generated MTU large enough for nonempty aligned data and
// require at least two fragments. Vary ordering and introduce one duplicate.
func FuzzFragment(f *testing.F) {
	d := startDriver(f)
	f.Add(byte(0), uint16(17), uint16(0), uint32(11))
	f.Add(byte(3), uint16(65535), uint16(127), uint32(0xf00dbeef))
	f.Add(byte(55), uint16(0), uint16(0), uint32(0xffffffff))
	f.Fuzz(func(t *testing.T, flags byte, extra, room uint16, id uint32) {
		tc := fragmentCase{v6: flags&1 != 0, proto: 253, id: id}
		header := 20
		if tc.v6 {
			if flags&2 != 0 {
				tc.repeated = chain6{{0, 8}}
				// A terminal Routing header brings all preceding
				// Destination Options into the repeated part.
				if count := int(flags>>3) % 7; count > 0 {
					for i := 1; i < count; i++ {
						tc.repeated = append(tc.repeated, extension6{60, 8 * (1 + int(room>>i&3))})
					}
					tc.repeated = append(tc.repeated, extension6{43, 24})
				}
			}
			header = 48 + tc.repeated.length()
		} else {
			tc.id &= 65535
			if flags&2 != 0 {
				tc.first = []byte{0x94, 4, 0, 0, 1, 1, 0, 0}
				tc.copied = tc.first[:4]
				header += 8
			}
		}
		tc.mtu = header + 8 + int(room%192)
		tc.size = tc.mtu - header + 9 + int(extra%384)
		input, output, parts := tc.reference()
		d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, input), 0, fragmentFrames(parts...))
		if flags&4 != 0 {
			slices.Reverse(parts)
		}
		n := int(flags) % len(parts)
		parts[0], parts[n] = parts[n], parts[0]
		d.check(t, opReassemble, fragmentFrames(parts...), 0, output)
		d.check(t, opReassemble, fragmentFrames(append(parts, parts[0])...), 1, nil)
	})
}

func TestDriverFirstFragment(t *testing.T) {
	d := startDriver(t)
	// Destination Options before Routing are repeated. The final
	// Destination Options header and the TCP header must fit together.
	tcp := make([]byte, 120)
	tcp[12] = 5 << 4
	pre := []byte{43, 0, 0, 0, 0, 0, 0, 0, 60, 0, 0, 0, 0, 0, 0, 0}
	post := []byte{6, 0, 0, 0, 0, 0, 0, 0}
	body := append(post, tcp...)
	input := encodePacket(v6src, v6dst, 64, 60, nil, append(bytes.Clone(pre), body...))
	d.check(t, opFragment, fragmentRequest(88, 17, input), 1, nil)
	pre[8] = 44
	split := func(n int) []byte {
		wrap := func(flags uint16, data []byte) []byte {
			h := append(bytes.Clone(pre), 60, 0)
			h = binary.BigEndian.AppendUint16(h, flags)
			h = binary.BigEndian.AppendUint32(h, 17)
			return encodePacket(v6src, v6dst, 64, 60, nil, append(h, data...))
		}
		return fragmentFrames(wrap(1, body[:n]), wrap(uint16(n), body[n:]))
	}
	d.check(t, opReassemble, split(24), 1, nil)
	d.check(t, opReassemble, split(80), 0, input)
	d.check(t, opFragment, fragmentRequest(144, 17, input), 0, split(80))
	atomic := encodePacket(v6src, v6dst, 64, 44, nil, []byte{253, 0, 0, 0, 0, 0, 0, 17, 0xaa})
	d.check(t, opReassemble, fragmentFrames(atomic), 1, nil)
}

func TestDriverIPv6UpperBoundaries(t *testing.T) {
	d := startDriver(t)
	// Place an eight-byte Destination Options header in the fragmentable
	// part. An eight-byte first piece then has zero upper-layer bytes.
	check := func(t *testing.T, proto byte, upper []byte, room int, valid bool) {
		t.Helper()
		body := append([]byte{proto, 0, 0, 0, 0, 0, 0, 0}, upper...)
		tc := fragmentCase{v6: true, proto: 60, mtu: 48 + room, id: 0x11223344}
		in, out, parts := tc.referencePayload(body)
		if len(in) <= tc.mtu || len(parts) < 2 {
			t.Fatal("fixture needs an oversized datagram")
		}
		frames := fragmentFrames(parts...)
		status := byte(0)
		if !valid {
			status, frames, out = 1, nil, nil
		}
		d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), status, frames)
		d.check(t, opReassemble, fragmentFrames(parts...), status, out)
		slices.Reverse(parts)
		d.check(t, opReassemble, fragmentFrames(parts...), status, out)
	}

	// Non-final pieces round down to eight bytes. The first piece must
	// still contain the complete upper header after that rounding.
	boundary := func(t *testing.T, proto byte, header int, upper []byte) {
		t.Helper()
		room := 8 + (header+7)/8*8
		check(t, proto, upper, room-1, false)
		check(t, proto, upper, room, true)
		check(t, proto, upper, room+7, true)
		check(t, proto, upper, room+8, true) // next aligned span
	}
	t.Run("UDP-Lite", func(t *testing.T) { boundary(t, 136, 8, make([]byte, 40)) })
	t.Run("SCTP", func(t *testing.T) { boundary(t, 132, 12, make([]byte, 40)) })

	// RFC 4340 §5 and RFC 5596 §2.2.1. Data Offset counts 32-bit words.
	// The generic header may be followed by an acknowledgement number,
	// a service code or reset details. Zero means an invalid Type/X pair.
	minWords := [2][16]byte{
		{0, 0, 3, 4, 4},
		{5, 7, 4, 6, 6, 6, 6, 7, 6, 6, 5}, // Type 10 is DCCP-Listen.
	}
	dccp := func(words, typeX byte, size int) []byte {
		b := make([]byte, size)
		b[4] = words
		b[8] = typeX
		return b
	}
	for x, minima := range minWords {
		for kind, words := range minima {
			t.Run(fmt.Sprintf("DCCP-type%d-X%d", kind, x), func(t *testing.T) {
				typeX := byte(2*kind + x)
				if words == 0 {
					check(t, 33, dccp(8, typeX, 64), 40, false)
					return
				}
				check(t, 33, dccp(words-1, typeX, 64), 40, false)
				boundary(t, 33, int(words)*4, dccp(words, typeX, 64))
				// Receivers ignore the three reserved high bits.
				check(t, 33, dccp(words, typeX|0xe0, 64), 40, true)
			})
		}
	}
	t.Run("DCCP-options", func(t *testing.T) {
		boundary(t, 33, 24, dccp(6, 0x15, 56)) // Listen, exactly three eight-byte units
		boundary(t, 33, 28, dccp(7, 0x15, 56)) // Listen with options
		boundary(t, 33, 20, dccp(5, 4, 56))
		boundary(t, 33, 28, dccp(7, 5, 56))
		boundary(t, 33, 1020, dccp(255, 5, 1056))
	})
	t.Run("DCCP-invalid-offset", func(t *testing.T) {
		for _, words := range []byte{0, 1, 11, 255} {
			check(t, 33, dccp(words, 4, 40), 24, false)
		}
	})
	t.Run("inner-IPv4", func(t *testing.T) {
		for words := 5; words <= 15; words++ {
			opts := make([]byte, 4*words-20)
			inner := encodePacket(v4src, v4dst, 64, 253, opts, make([]byte, 64))
			boundary(t, 4, 4*words, inner)
		}
		for words := byte(0); words < 5; words++ {
			inner := make([]byte, 64)
			inner[0] = 0x40 | words
			check(t, 4, inner, 32, false)
		}
	})
	t.Run("inner-IPv6", func(t *testing.T) {
		inner := encodePacket(v6src, v6dst, 64, 253, nil, make([]byte, 64))
		boundary(t, 41, 40, inner)
	})
	t.Run("ESP", func(t *testing.T) {
		esp := make([]byte, 64)
		binary.BigEndian.PutUint32(esp, 0x01020304)
		binary.BigEndian.PutUint32(esp[4:], 1)
		boundary(t, 50, 8, esp)
	})

	// Unknown terminals still leave their required extent to the caller.
	for _, proto := range []byte{253, 254} {
		check(t, proto, dccp(0, 5, 40), 8, true)
	}
}

func TestDriverIPv6TunnelShortTail(t *testing.T) {
	d := startDriver(t)
	// Both Fragment headers name IPv6, but only offset zero carries
	// the 40-byte inner header. The other fragment holds nine bytes.
	inner := encodePacket(v6src, v6dst, 64, 253, nil, make([]byte, 9))
	tc := fragmentCase{v6: true, proto: 41, mtu: 88, id: 7}
	in, out, parts := tc.referencePayload(inner)
	if len(parts) != 2 || len(parts[1]) != 48+9 || parts[1][40] != 41 {
		t.Fatal("expected a short noninitial IPv6 fragment")
	}
	d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), 0, fragmentFrames(parts...))
	d.check(t, opReassemble, fragmentFrames(parts...), 0, out)
	d.check(t, opReassemble, fragmentFrames(parts[1], parts[0]), 0, out)
}

func TestDriverIPv6TunnelMTU1280(t *testing.T) {
	d := startDriver(t)
	// The inner Destination Options header need not fit in fragment zero.
	innerData := make([]byte, 72)
	innerData[0] = 253
	inner := encodePacket(v6src, v6dst, 64, 60, nil, innerData)
	tc := fragmentCase{v6: true, proto: 60, mtu: 1280, id: 0x12345678}
	for _, room := range []int{24, 32, 40, 48} {
		t.Run(fmt.Sprintf("inner-bytes-%d", room), func(t *testing.T) {
			// The outer IPv6 and Fragment headers consume 48 bytes.
			// Use Pad1 bytes throughout the outer Destination Options.
			opts := make([]byte, tc.mtu-48-room)
			opts[0], opts[1] = 41, byte(len(opts)/8-1)
			in, out, parts := tc.referencePayload(append(opts, inner...))
			if len(parts) != 2 || len(parts[0]) != tc.mtu {
				t.Fatal("expected one full fragment and a tail")
			}
			relayHeader(in, 64, 2)
			for _, part := range parts {
				relayHeader(part, 64, 2)
			}
			request := fragmentRequest(tc.mtu, tc.id, in)
			if room < 40 {
				d.check(t, opFragment, request, 1, nil)
				out = nil
			} else {
				d.check(t, opFragment, request, 0, fragmentFrames(parts...))
				relayHeader(out, 63, 3)
			}
			// Model a peer even when our sender correctly refused the split.
			first := relayForward(t, d, parts[0])
			last := relayForward(t, d, parts[1])
			relayHeader(last, 63, 3)
			d.check(t, opWalk, first, 0, walkPayload(first[6], first[40:]))
			d.check(t, opReassemble, fragmentFrames(first, last), flag(out == nil), out)
			d.check(t, opReassemble, fragmentFrames(last, first), flag(out == nil), out)
		})
	}
}

func TestDriverFragmentECN(t *testing.T) {
	d := startDriver(t)
	for _, tc := range []fragmentCase{
		{proto: 17, mtu: 68, id: 7, size: 99},
		{v6: true, proto: 17, mtu: 96, id: 7, size: 99},
	} {
		_, out, parts := tc.reference()
		mark := func(raw []byte, code byte) []byte {
			p := bytes.Clone(raw)
			if tc.v6 {
				// Preserve both DSCP and flow label bits around ECN.
				p[0], p[1], p[2] = 0x6a, 0xc5|code<<4, 0x9e
			} else {
				p[1] = 0xb4 | code
				refreshIPv4Checksum(p)
			}
			return p
		}
		for mask := 0; mask < 64; mask++ {
			var marked [3][]byte
			seen := [4]bool{}
			for i, p := range parts {
				code := byte(mask>>(i*2)) & 3
				seen[code] = true
				marked[i] = mark(p, code)
			}
			code := byte(mask) & 3
			if seen[3] {
				code = 3
			}
			status, expected := byte(0), mark(out, code)
			if seen[0] && (seen[1] || seen[2] || seen[3]) {
				status, expected = 1, nil
			}
			for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
				in := fragmentFrames(marked[order[0]], marked[order[1]], marked[order[2]])
				d.check(t, opReassemble, in, status, expected)
			}
		}
	}
}

// Stress the maximum fragment count, including the highest legal IPv6
// offset. The stride visits every slot exactly once before wrapping.
func TestDriverFullBatch(t *testing.T) {
	d := startDriver(t)
	for _, tc := range []fragmentCase{
		{proto: 253, mtu: 28, size: 65515, id: 0xffff},
		{v6: true, proto: 253, mtu: 56, size: 65535, id: 0xffffffff},
	} {
		in, out, parts := tc.reference()
		d.check(t, opFragment, fragmentRequest(tc.mtu, tc.id, in), 0, fragmentFrames(parts...))
		if tc.v6 && len(parts) != 8192 {
			t.Fatal("expected a full IPv6 batch")
		}
		// Both 8190 and 8192 are coprime with 257.
		order := make([][]byte, len(parts))
		for i := range order {
			order[i] = parts[(len(parts)-1+257*i)%len(parts)]
		}
		d.check(t, opReassemble, fragmentFrames(order...), 0, out)
		d.check(t, opReassemble, fragmentFrames(order[:len(order)-1]...), 1, nil)
		d.check(t, opReassemble, fragmentFrames(append(order, order[0])...), 1, nil)
		order[len(order)/2] = order[0]
		d.check(t, opReassemble, fragmentFrames(order...), 1, nil)
	}
}
