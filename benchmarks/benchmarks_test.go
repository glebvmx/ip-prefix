// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"testing"

	"github.com/glebvmx/rattler-ip/oracle"
)

func TestHeapReport(t *testing.T) {
	const report = "Zones, in ms\n 0.04 0.05 0.05 1 ip_batch\n" +
		"The heap by phase, in KiB, without inlined calls\n 1 4 0 36 ip_probe\n"
	n, b := heapReport(report)
	if n != 0 || b != 0 {
		t.Fatal(n, b)
	}
	n, b = heapReport(report + " 2048 23 22 100 ip_batch\n")
	if n != 2048 || b != 23*1024 {
		t.Fatal(n, b)
	}
}

func TestIncompleteTrace(t *testing.T) {
	for _, broken := range []string{
		"",
		" 0.02 0.03 0.03 1 ip_batch\nThe heap by phase, in KiB\n",
		"The heap by phase, in KiB\n 1 4 0 36 ip_probe\n",
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("accepted incomplete trace %q", broken)
				}
			}()
			heapReport(broken)
		}()
	}
}

func TestWorkloads(t *testing.T) {
	for _, w := range matrix(true) {
		t.Run(w.name(), func(t *testing.T) {
			wire := w.fixture()
			if !bytes.Equal(wire, w.fixture()) {
				t.Fatal("nonreproducible input")
			}
			rows := decode(wire, w.width)
			if w.op == "lpm" || w.op == "radix" {
				ref := workload{"lpm", w.shape, w.width, w.n}
				if !bytes.Equal(wire, ref.fixture()) {
					t.Fatal("radix and LPM inputs differ")
				}
				if len(rows)-w.n != w.operations() {
					t.Fatal("query count")
				}
				for i, q := range rows[w.n:] {
					match := oracle.LPM(rows[:w.n], q.Addr())
					if i%2 == 0 && match < 0 {
						t.Fatal("expected hit")
					}
					if i%2 == 1 && ((w.shape == "nested" && match != 0) || (w.shape == "uniform" && match != -1)) {
						t.Fatalf("unexpected miss or default index %d", match)
					}
				}
			} else if len(rows) != w.n {
				t.Fatal("bad table size")
			}
			if w.op == "aggregate" && len(oracle.Aggregate(rows)) > len(rows)/4 {
				t.Fatal("sibling groups did not merge")
			}
			if w.shape == "all-lengths" {
				for i := 0; i <= 8*w.width; i++ {
					if rows[2*i].Bits() != i {
						t.Fatalf("missing prefix length %d", i)
					}
				}
			}
		})
	}
}
