// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
)

const (
	opChecksum byte = 12 + iota
	opReplace
	opPacket
	opForward
	opWalk
	opBuild

	opBuildIPv4      byte = 20
	opForwardOutcome byte = 21
)

var (
	v4src = netip.MustParseAddr("192.0.2.1")
	v4dst = netip.MustParseAddr("198.51.100.9")
	v6src = netip.MustParseAddr("2001:db8::1")
	v6dst = netip.MustParseAddr("::ffff:192.0.2.1")
)

// Sum whole words in a wide accumulator, deferring all carries to the end.
// Neither incremental equation nor per-byte folding is shared with Rattler.
func wireChecksum(data []byte) uint16 {
	var sum uint64
	for len(data) >= 2 {
		sum += uint64(binary.BigEndian.Uint16(data))
		data = data[2:]
	}
	if len(data) != 0 {
		sum += uint64(data[0]) << 8
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	return ^uint16(sum)
}

func wordBytes(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }

func TestDriverForwardPrimitives(t *testing.T) {
	d := startDriver(t)
	for _, raw := range [][]byte{
		nil, {0}, {1}, {0xff, 0xff}, {1, 2, 3}, {0, 1, 0xf2, 3, 0xf4, 0xf5, 0xf6, 0xf7},
		bytes.Repeat([]byte{255}, 131077),
	} {
		d.check(t, opChecksum, raw, 0, wordBytes(wireChecksum(raw)))
	}
	// RFC 1624 section 4. A shortcut derived from RFC 1141 gives the wrong zero.
	d.check(t, opReplace, []byte{0xdd, 0x2f, 0x55, 0x55, 0x32, 0x85}, 0, []byte{0, 0})
	for _, n := range []int{0, 1, 5, 7} {
		d.check(t, opReplace, make([]byte, n), 1, nil)
	}
	for _, rest := range []uint16{1, 0x4500, 0xffff} {
		for _, old := range []uint16{0, 1, 0xfffe, 0xffff} {
			for _, next := range []uint16{0, 1, 0xfffe, 0xffff} {
				check := wireChecksum(append(wordBytes(rest), wordBytes(old)...))
				updated := wireChecksum(append(wordBytes(rest), wordBytes(next)...))
				req := append(wordBytes(check), wordBytes(old)...)
				d.check(t, opReplace, append(req, wordBytes(next)...), 0, wordBytes(updated))
			}
		}
	}
}

// Decode the option envelope only. End of list in IPv4 requires zero fill.
// The IPv6 length byte counts data, while the IPv4 length includes kind and length.
func validOptions(opts []byte, ipv4 bool) bool {
	for i := 0; i < len(opts); {
		if opts[i] == 0 && ipv4 {
			return bytes.Count(opts[i:], []byte{0}) == len(opts)-i
		}
		if (ipv4 && opts[i] == 1) || (!ipv4 && opts[i] == 0) {
			i++
			continue
		}
		if i+1 >= len(opts) {
			return false
		}
		n := int(opts[i+1])
		if !ipv4 {
			n += 2
		}
		if n < 2 || i+n > len(opts) {
			return false
		}
		i += n
	}
	return true
}

func encodePacket(src, dst netip.Addr, hops, proto byte, opts, data []byte) []byte {
	if src.BitLen() != dst.BitLen() {
		return nil
	}
	if src.Is4() {
		n := 20 + len(opts)
		if n > 60 || n%4 != 0 || !validOptions(opts, true) || n+len(data) > 65535 {
			return nil
		}
		h := make([]byte, n)
		h[0], h[8], h[9] = 0x40|byte(n/4), hops, proto
		binary.BigEndian.PutUint16(h[2:], uint16(n+len(data)))
		copy(h[12:], src.AsSlice())
		copy(h[16:], dst.AsSlice())
		copy(h[20:], opts)
		binary.BigEndian.PutUint16(h[10:], wireChecksum(h))
		return append(h, data...)
	}
	if len(opts) != 0 || len(data) > 65535 {
		return nil
	}
	h := make([]byte, 40)
	h[0], h[6], h[7] = 0x60, proto, hops
	binary.BigEndian.PutUint16(h[4:], uint16(len(data)))
	copy(h[8:], src.AsSlice())
	copy(h[24:], dst.AsSlice())
	return append(h, data...)
}

func (d driver) buildPacket(t *testing.T, src, dst netip.Addr, hops, proto byte, opts, data []byte) []byte {
	t.Helper()
	req := append(addrBytes(src), addrBytes(dst)...)
	req = append(req, hops, proto, byte(len(opts)))
	req = append(req, opts...)
	out := encodePacket(src, dst, hops, proto, opts, data)
	d.check(t, opBuild, append(req, data...), flag(out == nil), out)
	if out != nil {
		d.inspectPacket(t, out)
	}
	return out
}

func TestDriverBuildIPv4(t *testing.T) {
	d := startDriver(t)
	check := func(ttl byte, id uint16, df bool, opts, data []byte) {
		t.Helper()
		req := append(addrBytes(v4src), addrBytes(v4dst)...)
		req = append(req, ttl, 253, byte(len(opts)))
		req = append(req, opts...)
		req = binary.BigEndian.AppendUint16(req, id)
		req = append(req, flag(df))
		req = append(req, data...)

		want := encodePacket(v4src, v4dst, ttl, 253, opts, data)
		if want == nil {
			d.check(t, opBuildIPv4, req, 1, nil)
			return
		}
		binary.BigEndian.PutUint16(want[4:], id)
		if df {
			binary.BigEndian.PutUint16(want[6:], 0x4000)
		}
		refreshIPv4Checksum(want)
		got := relayReply(t, d, opBuildIPv4, req, want)
		if wireChecksum(got[:20+len(opts)]) != 0 {
			t.Fatal("invalid IPv4 header checksum")
		}
		d.inspectPacket(t, got)
	}

	for _, df := range []bool{false, true} {
		for _, id := range []uint16{0, 0x12ff, 0x1300, 0xffff} {
			check(64, id, df, nil, nil)
			// A 1,500-byte datagram including the four-byte option.
			check(2, id, df, []byte{0x94, 4, 0, 0}, bytes.Repeat([]byte{0xa5}, 1476))
		}
		check(1, 7, df, make([]byte, 40), make([]byte, 65535-60))
		check(1, 7, df, make([]byte, 40), make([]byte, 65536-60))
		check(64, 7, df, []byte{0x94, 1, 0, 0}, nil)
		check(64, 7, df, []byte{1}, nil)
		check(64, 7, df, make([]byte, 44), nil)
	}
}

func TestDriverRejectBuildIPv4Fields(t *testing.T) {
	d := startDriver(t)
	request := func(src, dst netip.Addr, fields ...byte) []byte {
		req := append(addrBytes(src), addrBytes(dst)...)
		req = append(req, 64, 253, 0)
		return append(req, fields...)
	}
	for _, bad := range [][]byte{
		request(v6src, v4dst, 0, 7, 1),
		request(v4src, v6dst, 0, 7, 1),
		request(v6src, v6dst, 0, 7, 1),
		request(v4src, v4dst),
		request(v4src, v4dst, 0),
		request(v4src, v4dst, 0, 7),
		request(v4src, v4dst, 0, 7, 2),
	} {
		d.check(t, opBuildIPv4, bad, 1, nil)
	}
}

func headerLength(raw []byte) int {
	if len(raw) >= 20 && raw[0]>>4 == 4 && int(binary.BigEndian.Uint16(raw[2:])) == len(raw) {
		n := int(raw[0]&0xf) * 4
		if n >= 20 && n <= len(raw) && validOptions(raw[20:n], true) {
			return n
		}
	}
	if len(raw) >= 40 && raw[0]>>4 == 6 && int(binary.BigEndian.Uint16(raw[4:])) == len(raw)-40 {
		return 40
	}
	return 0
}

func TestDriverForwardDualZero(t *testing.T) {
	d := startDriver(t)
	opts := []byte{0x94, 4, 0, 0}
	raw := encodePacket(v4src, v4dst, 2, 253, opts, []byte{1, 2, 3})
	// Move the checksum into the initially zero ID word. The sum of
	// the other words now admits either representation of zero.
	copy(raw[4:6], raw[10:12])
	for _, zero := range []uint16{0x0000, 0xffff} {
		binary.BigEndian.PutUint16(raw[10:], zero)
		if wireChecksum(raw[:20+len(opts)]) != 0 {
			t.Fatalf("invalid dual-zero fixture for checksum %#04x", zero)
		}
		d.inspectPacket(t, raw)
	}
}

func TestDriverIPv4ForwardOutcome(t *testing.T) {
	d := startDriver(t)
	const (
		forwarded byte = iota
		expired
		badChecksum
	)
	for _, tc := range []struct {
		name    string
		ttl     byte
		corrupt bool
		want    byte
	}{
		{"ttl0-valid", 0, false, expired},
		{"ttl0-invalid", 0, true, expired},
		{"ttl1-valid", 1, false, expired},
		{"ttl1-invalid", 1, true, expired},
		{"ttl2-valid", 2, false, forwarded},
		{"ttl2-invalid", 2, true, badChecksum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := []byte{1, 1, 0, 0}
			raw := encodePacket(v4src, v4dst, tc.ttl, 253, opts, []byte{7, 8, 9})
			if tc.corrupt {
				raw[10] ^= 1
			}
			if (wireChecksum(raw[:20+len(opts)]) != 0) != tc.corrupt {
				t.Fatal("unexpected input checksum")
			}
			want := bytes.Clone(raw)
			if tc.want == forwarded {
				want[8]--
				refreshIPv4Checksum(want)
			}
			d.check(t, opForwardOutcome, raw, 0, append(want, tc.want))
		})
	}
}

func (d driver) inspectPacket(t *testing.T, raw []byte) {
	t.Helper()
	n := headerLength(raw)
	if n == 0 {
		for _, op := range []byte{opPacket, opForward, opWalk} {
			d.check(t, op, raw, 1, nil)
		}
		return
	}
	v4 := raw[0]>>4 == 4
	at, proto, src, width := 7, raw[6], 8, 16
	if v4 {
		at, proto, src, width = 8, raw[9], 12, 4
	}
	a, _ := netip.AddrFromSlice(raw[src : src+width])
	b, _ := netip.AddrFromSlice(raw[src+width : src+width*2])
	want := append(addrBytes(a), addrBytes(b)...)
	want = append(want, raw[at], proto, byte(n))
	d.check(t, opPacket, raw, 0, append(want, raw...))

	if raw[at] <= 1 || (v4 && wireChecksum(raw[:n]) != 0) {
		d.check(t, opForward, raw, 1, nil)
	} else {
		fwd := bytes.Clone(raw)
		fwd[at]--
		if v4 {
			// Recompute from scratch after updating the TTL.
			clear(fwd[10:12])
			binary.BigEndian.PutUint16(fwd[10:], wireChecksum(fwd[:n]))
		}
		d.check(t, opForward, raw, 0, fwd)
	}
	var tail []byte
	if !v4 {
		tail = walkPayload(proto, raw[n:])
	}
	d.check(t, opWalk, raw, flag(tail == nil), tail)
}

func walkPayload(proto byte, payload []byte) []byte {
	pos, fragment := 0, false
	for count := byte(0); ; count++ {
		switch proto {
		case 0, 43, 44, 51, 60:
		default:
			return append([]byte{proto, count}, payload[pos:]...)
		}
		if count == 8 || len(payload)-pos < 8 || (proto == 0 && pos != 0) {
			return nil
		}
		h := payload[pos:]
		n := int(h[1])
		length := 8 * (1 + n)
		switch proto {
		case 44:
			if fragment {
				return nil
			}
			fragment = true
			length = 8
			frag := binary.BigEndian.Uint16(h[2:])
			if frag&1 != 0 && (len(h) == 8 || len(h)%8 != 0) {
				return nil
			}
			if frag>>3 != 0 {
				return append([]byte{h[0], count + 1}, h[8:]...)
			}
		case 51:
			if n < 2 || n%2 != 0 {
				return nil
			}
			length = 4 * (n + 2)
		}
		if length > len(h) || ((proto == 0 || proto == 60) && !validOptions(h[2:length], false)) {
			return nil
		}
		pos += length
		proto = h[0]
	}
}

func TestDriverDatagrams(t *testing.T) {
	d := startDriver(t)
	for ttl := 0; ttl < 256; ttl++ {
		d.buildPacket(t, v4src, v4dst, byte(ttl), 17, nil, []byte{7, 8, 9})
		d.buildPacket(t, v6src, v6dst, byte(ttl), 17, nil, []byte{7, 8, 9})
	}
	for n := 0; n <= 44; n++ {
		d.buildPacket(t, v4src, v4dst, 64, 6, bytes.Repeat([]byte{1}, n), nil)
	}
	for _, opts := range [][]byte{
		{1, 0, 0, 0}, {0x94, 4, 0, 0}, {0, 1, 0, 0},
		{0x94, 1, 0, 0}, {0x94, 5, 0, 0}, {1, 1, 1, 0x94},
	} {
		d.buildPacket(t, v4src, v4dst, 2, 1, opts, nil)
		// Exercise malformed options even when construction rejects them.
		wire := encodePacket(v4src, v4dst, 64, 1, make([]byte, 4), nil)
		copy(wire[20:], opts)
		d.inspectPacket(t, wire)
	}
	d.buildPacket(t, v4src, v6dst, 1, 0, nil, nil)
	d.buildPacket(t, v6src, v4dst, 1, 0, nil, nil)
	d.buildPacket(t, v6src, v6dst, 1, 0, make([]byte, 4), nil)
	for _, n := range []int{65515, 65516} {
		d.buildPacket(t, v4src, v4dst, 2, 17, nil, make([]byte, n))
	}
	for _, n := range []int{65535, 65536} {
		d.buildPacket(t, v6src, v6dst, 2, 17, nil, make([]byte, n))
	}

	v4 := encodePacket(v4src, v4dst, 64, 6, []byte{1, 1, 0, 0}, []byte{1, 2, 3})
	v6 := encodePacket(v6src, v6dst, 64, 17, nil, []byte{4, 5})
	for _, wire := range [][]byte{v4, v6} {
		for n := 0; n < len(wire); n++ {
			d.inspectPacket(t, wire[:n])
		}
		d.inspectPacket(t, append(bytes.Clone(wire), 0))
		for i := range wire {
			bad := bytes.Clone(wire)
			bad[i] ^= 0xff
			d.inspectPacket(t, bad)
		}
	}
	for ihl := 0; ihl < 16; ihl++ {
		bad := bytes.Clone(v4)
		bad[0] = 0x40 | byte(ihl)
		d.inspectPacket(t, bad)
	}
}

func TestDriverExtensions(t *testing.T) {
	d := startDriver(t)
	for _, tc := range []struct {
		kind byte
		data []byte
	}{
		{0, []byte{17, 0, 1, 4, 0, 0, 0, 0}},
		{0, []byte{17, 0, 1, 5, 0, 0, 0, 0}},
		{60, []byte{17, 0, 0, 0, 0, 0, 0, 1}},
		{60, []byte{17, 1, 0, 0, 0, 0, 0, 0}},
		{43, []byte{0, 0, 0, 0, 0, 0, 0, 0, 17, 0, 0, 0, 0, 0, 0, 0}},
		{44, []byte{44, 0, 0, 0, 1, 2, 3, 4, 17, 0, 0, 0, 5, 6, 7, 8}},
		{44, []byte{60, 0, 0, 8, 1, 2, 3, 4, 0xff}},
		{44, []byte{17, 0, 0, 1, 1, 2, 3, 4}},
		{44, []byte{17, 0, 0, 1, 1, 2, 3, 4, 1}},
		{44, []byte{17, 0, 0, 1, 1, 2, 3, 4, 1, 2, 3, 4, 5, 6, 7, 8}},
		{50, []byte{0xff}}, {59, nil}, {253, []byte{1, 2, 3}},
	} {
		d.buildPacket(t, v6src, v6dst, 64, tc.kind, nil, tc.data)
	}
	for n := byte(0); n <= 4; n++ {
		h := make([]byte, 4*(int(n)+2))
		h[0], h[1] = 6, n
		d.buildPacket(t, v6src, v6dst, 64, 51, nil, h)
	}
	for _, n := range []int{1, 8, 9} {
		chain := bytes.Repeat([]byte{60, 0, 0, 0, 0, 0, 0, 0}, n)
		chain[len(chain)-8] = 6
		d.buildPacket(t, v6src, v6dst, 64, 0, nil, append(chain, 9, 8, 7))
	}
}

func FuzzPacket(f *testing.F) {
	d := startDriver(f)
	f.Add(byte(0), encodePacket(v4src, v4dst, 64, 17, nil, nil))
	f.Add(byte(0), encodePacket(v6src, v6dst, 64, 44, nil, []byte{6, 0, 0, 8, 1, 2, 3, 4}))
	f.Add(byte(1), []byte{2, 6, 4, 0x94, 4, 0, 0, 0xaa})
	f.Add(byte(2), []byte{64, 60, 6, 0, 1, 4, 0, 0, 0, 0})
	f.Add(byte(3), []byte{0xcd, 0x7a, 0x55, 0x55, 0x32, 0x85})
	f.Fuzz(func(t *testing.T, kind byte, raw []byte) {
		if len(raw) > 4096 {
			return
		}
		switch kind % 4 {
		case 0:
			d.inspectPacket(t, raw)
		case 1:
			if len(raw) >= 3 {
				n := min(int(raw[2])%45, len(raw)-3)
				d.buildPacket(t, v4src, v4dst, raw[0], raw[1], raw[3:3+n], raw[3+n:])
			}
		case 2:
			if len(raw) >= 2 {
				d.buildPacket(t, v6src, v6dst, raw[0], raw[1], nil, raw[2:])
			}
		case 3:
			d.check(t, opChecksum, raw, 0, wordBytes(wireChecksum(raw)))
			if len(raw) >= 6 && binary.BigEndian.Uint16(raw) != 0 {
				wire := bytes.Clone(raw)
				req := append(wordBytes(wireChecksum(wire)), raw[2:6]...)
				copy(wire[2:4], wire[4:6])
				d.check(t, opReplace, req, 0, wordBytes(wireChecksum(wire)))
			}
		}
	})
}
