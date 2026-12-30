// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const (
	parseAddr byte = iota + 1
	formatAddr
	parsePrefix
	formatPrefix
	boundaries
	contains
	relations
	aggregate
	lookup
	fromOctets
	radixLookup
)

type driver struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out io.ReadCloser
}

// Each test or fuzz worker owns one sequential stream of framed requests.
func startDriver(t testing.TB) driver {
	t.Helper()
	path := os.Getenv("RATTLER_IP_DRIVER")
	if path == "" {
		if os.Getenv("RATTLER_IP_REQUIRE_DRIVER") == "1" {
			t.Fatal("RATTLER_IP_DRIVER must be set for integration checks")
		}
		t.Skip("set RATTLER_IP_DRIVER to test the Rattler executable")
	}
	if !filepath.IsAbs(path) {
		t.Fatal("expected an absolute RATTLER_IP_DRIVER path")
	}
	cmd := exec.Command(path)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		timer := time.AfterFunc(5*time.Second, func() { cmd.Process.Kill() })
		defer timer.Stop()
		if err := cmd.Wait(); err != nil {
			t.Errorf("driver exit: %v", err)
		}
	})
	return driver{cmd, in, out}
}

func (d driver) check(t *testing.T, op byte, input []byte, status byte, want []byte) {
	t.Helper()
	timeout := time.AfterFunc(10*time.Second, func() { d.cmd.Process.Kill() })
	defer timeout.Stop()
	frame := binary.BigEndian.AppendUint32([]byte{op}, uint32(len(input)))
	if _, err := d.in.Write(append(frame, input...)); err != nil {
		t.Fatalf("op %d write: %v", op, err)
	}
	var header [5]byte
	if _, err := io.ReadFull(d.out, header[:]); err != nil {
		t.Fatalf("op %d on %x: %v", op, input, err)
	}
	n := binary.BigEndian.Uint32(header[1:])
	if n > 1<<20 {
		t.Fatalf("op %d unexpected response length %d", op, n)
	}
	got := make([]byte, n)
	if _, err := io.ReadFull(d.out, got); err != nil {
		t.Fatalf("op %d read: %v", op, err)
	}
	if header[0] != status || !bytes.Equal(got, want) {
		t.Fatalf("op %d on %x returned (%d, %x), want (%d, %x)", op, input, header[0], got, status, want)
	}
}

func addrBytes(a netip.Addr) []byte {
	tag := byte(6)
	if a.Is4() {
		tag = 4
	}
	return append([]byte{tag}, a.AsSlice()...)
}

func prefixBytes(p netip.Prefix) []byte {
	return append(addrBytes(p.Addr()), byte(p.Bits()))
}

func tableBytes(table []netip.Prefix) []byte {
	var out []byte
	for _, p := range table {
		out = append(out, prefixBytes(p)...)
	}
	return out
}

func flag(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func (d driver) address(t *testing.T, s string) {
	t.Helper()
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		d.check(t, parseAddr, []byte(s), 1, nil)
		return
	}
	input, canonical := addrBytes(a), []byte(a.String())
	d.check(t, parseAddr, []byte(s), 0, input)
	d.check(t, formatAddr, input, 0, canonical)
	d.check(t, parseAddr, canonical, 0, input)
	d.check(t, fromOctets, a.AsSlice(), 0, input)
}

func (d driver) prefix(t *testing.T, s string) {
	t.Helper()
	p, err := netip.ParsePrefix(s)
	if err != nil {
		d.check(t, parsePrefix, []byte(s), 1, nil)
		return
	}
	input, canonical := prefixBytes(p), []byte(p.String())
	d.check(t, parsePrefix, []byte(s), 0, input)
	d.check(t, formatPrefix, input, 0, canonical)
	d.check(t, parsePrefix, canonical, 0, input)
	d.bounds(t, p)
}

func (d driver) bounds(t *testing.T, p netip.Prefix) {
	t.Helper()
	want := prefixBytes(p.Masked())
	want = append(want, addrBytes(Last(p))...)
	want = append(want, addrBytes(mask(p))...)
	d.check(t, boundaries, prefixBytes(p), 0, want)
	d.check(t, boundaries, prefixBytes(p.Masked()), 0, want)
}

func (d driver) membership(t *testing.T, p netip.Prefix, a netip.Addr) {
	t.Helper()
	d.check(t, contains, append(prefixBytes(p), addrBytes(a)...), 0, []byte{flag(p.Contains(a))})
}

func (d driver) pair(t *testing.T, p, q netip.Prefix) {
	t.Helper()
	common, ok := Intersection(p, q)
	want := []byte{flag(ok), flag(ok && p.Bits() >= q.Bits()), flag(ok && p.Bits() <= q.Bits())}
	if ok {
		want = append(want, prefixBytes(common)...)
	}
	d.check(t, relations, append(prefixBytes(p), prefixBytes(q)...), 0, want)
	want[1], want[2] = want[2], want[1]
	d.check(t, relations, append(prefixBytes(q), prefixBytes(p)...), 0, want)
}

func (d driver) table(t *testing.T, table []netip.Prefix, addr netip.Addr) {
	t.Helper()
	raw, compact := tableBytes(table), tableBytes(Aggregate(table))
	d.check(t, aggregate, raw, 0, compact)
	d.check(t, aggregate, compact, 0, compact)
	i := LPM(table, addr)
	want := binary.BigEndian.AppendUint32(nil, uint32(i))
	request := append(addrBytes(addr), raw...)
	d.check(t, lookup, request, 0, want)
	if i >= 0 {
		want = append(want, prefixBytes(table[i])...)
	}
	d.check(t, radixLookup, request, 0, want)
}
