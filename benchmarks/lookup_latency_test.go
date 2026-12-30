// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glebvmx/rattler-ip/oracle"
)

// Only the explicitly invoked test recorder runs clocked measurements.
var lookupOut = flag.String("lookup-out", "", "new directory for paired Go lookup measurements")

const pairs = 8
const lookupCount = 128000
const lookupHeader = "case,stream,method,pair,position,prefixes,queries,passes,operations,elapsed_ns,allocations,allocation_bytes,gc_cycles,fixture_sha256,queries_sha256,one_pass_hex,timed_hex"
const medianHeader = "case,stream,queries,plain_ns_per_lookup,packed_ns_per_lookup,median_paired_change_pct,min_paired_change_pct,max_paired_change_pct,packed_faster_pairs,plain_nodes_per_pass,packed_nodes_per_pass,plain_candidates_per_pass,packed_candidates_per_pass"

// The original million-row workloads have eight queries. For a separate
// sensitivity check, spread 128 hits across the original input order and
// interleave the same addresses with their top bit set.
func spread(table []netip.Prefix) []netip.Addr {
	qs := make([]netip.Addr, 0, 256)
	for i := range 128 {
		a := table[(2*i+1)*len(table)/256].Addr()
		b := a.AsSlice()
		b[0] |= 0x80
		miss, ok := netip.AddrFromSlice(b)
		if !ok {
			panic("bad query width")
		}
		qs = append(qs, a, miss)
	}
	return qs
}

type visits struct{ nodes, rows int }

func (v *visits) count(n *bucketNode, x netip.Addr) {
	for ; n != nil; n = n.edge[bit(x, n.depth)] {
		v.nodes++
		v.rows += len(n.rows)
	}
}

type observation struct{ elapsed, calls, allocated, cycles uint64 }

func measureLookup(root *bucketNode, qs []netip.Addr, passes int, expected uint64) observation {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	var result uint64
	start := time.Now()
	for range passes {
		for _, x := range qs {
			result = result*65599 ^ uint64(root.lookup(x)+1)
		}
	}
	elapsed := time.Since(start)
	runtime.ReadMemStats(&b)
	if result != expected || elapsed <= 0 {
		panic("lookup result or timing mismatch")
	}
	return observation{uint64(elapsed), b.Mallocs - a.Mallocs, b.TotalAlloc - a.TotalAlloc, uint64(b.NumGC - a.NumGC)}
}

func readCSV(path string) [][]string {
	data, e := os.ReadFile(path)
	check(e)
	rows, e := csv.NewReader(bytes.NewReader(data)).ReadAll()
	check(e)
	return rows[1:]
}

type latencyRun struct {
	raw, summary bytes.Buffer
	replay       [][]string
}

func (run *latencyRun) observe(prefix string, root *bucketNode, qs []netip.Addr, passes int, expected uint64) observation {
	if run.replay == nil {
		return measureLookup(root, qs, passes, expected)
	}
	row := run.replay[0]
	run.replay = run.replay[1:]
	if len(row) != 17 || strings.Join(row[:9], ",") != prefix {
		panic("sample identity mismatch")
	}
	field := func(i int) uint64 { v, e := strconv.ParseUint(row[i], 10, 64); check(e); return v }
	if field(9) == 0 {
		panic("empty lookup timing")
	}
	return observation{field(9), field(10), field(11), field(12)}
}

func median(v []float64) float64 {
	slices.Sort(v)
	return (v[len(v)/2-1] + v[len(v)/2]) / 2
}

func (run *latencyRun) stream(w workload, table []netip.Prefix, trees [2]*bucketNode, qs []netip.Addr, stream, fixture, ref string) {
	var work [2]visits
	var wire []byte
	hits := make([]uint64, len(qs))
	for i, x := range qs {
		wire = append(wire, x.AsSlice()...)
		expected := oracle.LPM(table, x)
		for k, tree := range trees {
			if tree.lookup(x) != expected {
				panic("model differs from oracle")
			}
			work[k].count(tree, x)
		}
		hits[i] = uint64(expected + 1)
	}
	if lookupCount%len(qs) != 0 {
		panic("partial query pass")
	}
	passes := lookupCount / len(qs)
	var timed, one uint64
	for pass := range passes {
		for _, hit := range hits {
			timed = timed*65599 ^ hit
		}
		if pass == 0 {
			one = timed
		}
	}
	if stream == "original" && fmt.Sprintf("%x,%s", one, fixture) != ref {
		panic("original fixture mismatch")
	}
	suffix := fmt.Sprintf("%s,%x,%x,%x", fixture, sha256.Sum256(wire), one, timed)
	if run.replay == nil {
		runtime.GC()
		for _, n := range trees {
			measureLookup(n, qs, passes, timed)
		}
	}
	var ns [2][]float64
	var change []float64
	faster := 0
	for pair := range pairs {
		var elapsed [2]uint64
		for position := range 2 {
			k := (pair + position) % 2
			method := [2]string{"plain", "packed"}[k]
			prefix := fmt.Sprintf("%s,%s,%s,%d,%d,%d,%d,%d,%d", w.name(), stream, method, pair+1, position+1, w.n, len(qs), passes, lookupCount)
			m := run.observe(prefix, trees[k], qs, passes, timed)
			elapsed[k] = m.elapsed
			ns[k] = append(ns[k], float64(m.elapsed)/lookupCount)
			fmt.Fprintf(&run.raw, "%s,%d,%d,%d,%d,%s\n", prefix, m.elapsed, m.calls, m.allocated, m.cycles, suffix)
		}
		if elapsed[1] < elapsed[0] {
			faster++
		}
		change = append(change, 100*(float64(elapsed[1])/float64(elapsed[0])-1))
	}
	med := median(change)
	fmt.Fprintf(&run.summary, "%s,%s,%d,%.3f,%.3f,%.3f,%.3f,%.3f,%d,%d,%d,%d,%d\n",
		w.name(), stream, len(qs), median(ns[0]), median(ns[1]), med, change[0], change[pairs-1], faster, work[0].nodes, work[1].nodes, work[0].rows, work[1].rows)
}

func (run *latencyRun) fixture(w workload, ref string, shapeRow []string) {
	data := w.fixture()
	rows := decode(data, w.width)
	table := rows[:w.n]
	qs := make([]netip.Addr, len(rows)-w.n)
	for i, p := range rows[w.n:] {
		qs[i] = p.Addr()
	}
	trees := [2]*bucketNode{model(table), model(table)}
	trees[1].pack()
	for k, n := range trees {
		var s shape
		s.count(n)
		if strconv.Itoa(s.rows) != shapeRow[1] || strconv.Itoa(s.nodes) != shapeRow[4+3*k] {
			panic("shape differs from construction experiment")
		}
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	run.stream(w, table, trees, qs, "original", sum, ref)
	run.stream(w, table, trees, spread(table), "spread", sum, ref)
}

func TestPackedLookup(t *testing.T) {
	dir := *lookupOut
	var run latencyRun
	if dir != "" {
		if runtime.GOOS != "linux" || runtime.GOMAXPROCS(0) != 1 {
			t.Fatal("record on Linux with GOMAXPROCS=1")
		}
		check(os.Mkdir(dir, 0755))
	} else {
		dir = "latency"
		run.replay = readCSV("latency/samples.csv")
		if len(run.replay) != 16*2*2*pairs {
			t.Fatal("incomplete latency data")
		}
	}
	started := time.Now().UTC()
	fmt.Fprintln(&run.raw, lookupHeader)
	fmt.Fprintln(&run.summary, medianHeader)
	refs := map[string]string{}
	for _, row := range readCSV("results/samples.csv") {
		if strings.HasPrefix(row[0], "radix-") && row[1] == "go" {
			refs[row[0]] = row[10] + "," + row[11]
		}
	}
	shapes := map[string][]string{}
	for _, row := range readCSV("construction/shapes.csv") {
		shapes[row[0]] = row
	}
	for _, w := range matrix(false) {
		if w.op == "radix" {
			if *lookupOut != "" {
				fmt.Println(w.name())
			}
			run.fixture(w, refs[w.name()], shapes[w.name()])
		}
	}
	sources := ""
	for _, path := range []string{"inputs.go", "packing_test.go", "lookup_latency_test.go", "results/samples.csv", "construction/shapes.csv"} {
		sources += path + "_sha256=" + digest(path) + "\n"
	}
	meta := filepath.Join(dir, "environment.txt")
	if *lookupOut != "" {
		exe, err := os.Executable()
		check(err)
		info, err := os.ReadFile("/proc/cpuinfo")
		check(err)
		env := fmt.Sprintf("started_utc=%s\ngo=%s\narch=%s\nGOMAXPROCS=1\npairs=%d\nworker_sha256=%s\n", started.Format(time.RFC3339), runtime.Version(), runtime.GOARCH, pairs, digest(exe))
		for _, line := range strings.Split(string(info), "\n") {
			if strings.HasPrefix(line, "model name") {
				env += "cpu=" + strings.TrimSpace(strings.SplitN(line, ":", 2)[1]) + "\n"
				break
			}
		}
		check(os.WriteFile(meta, []byte(env+sources), 0644))
		check(os.WriteFile(filepath.Join(dir, "samples.csv"), run.raw.Bytes(), 0644))
		check(os.WriteFile(filepath.Join(dir, "summary.csv"), run.summary.Bytes(), 0644))
	} else {
		env, err := os.ReadFile(meta)
		check(err)
		if !strings.HasSuffix(string(env), sources) {
			t.Fatal("source or input mismatch")
		}
		for file, want := range map[string][]byte{"samples.csv": run.raw.Bytes(), "summary.csv": run.summary.Bytes()} {
			got, err := os.ReadFile(filepath.Join(dir, file))
			check(err)
			if !bytes.Equal(got, want) {
				t.Fatal("replay mismatch", file)
			}
		}
	}
	var hashes string
	for _, f := range []string{"environment.txt", "samples.csv", "summary.csv"} {
		hashes += digest(filepath.Join(dir, f)) + "  " + f + "\n"
	}
	path := filepath.Join(dir, "SHA256SUMS")
	if *lookupOut != "" {
		check(os.WriteFile(path, []byte(hashes), 0644))
	} else {
		data, e := os.ReadFile(path)
		check(e)
		if hashes != string(data) {
			t.Fatal("invalid latency manifest")
		}
	}
}

func TestPackedLookupRowIdentity(t *testing.T) {
	table := []netip.Prefix{}
	for _, s := range []string{"0.0.0.0/0", "::/0", "192.0.2.43/24", "2001:db8::9/64"} {
		table = append(table, netip.MustParsePrefix(s))
	}
	// Force chains containing both shorter and longer matches and ties on
	// opposite sides of removed unary edges. The earlier row has host bits.
	for range 16 {
		for _, s := range []string{"192.0.2.129/25", "2001:db8::b/65", "::ffff:192.0.2.217/120"} {
			table = append(table, netip.MustParsePrefix(s))
		}
	}
	for _, s := range []string{"192.0.2.198/25", "2001:db8::22/65", "::ffff:192.0.2.1/120", "192.0.2.122/24", "2001:db8::8/64", "192.0.2.254/32", "2001:db8::ffff/128"} {
		table = append(table, netip.MustParsePrefix(s))
	}
	root := model(table)
	validate := func() {
		for address, index := range map[string]int{
			"198.51.100.1": 0, "2001:db9::1": 1, "192.0.2.18": 2, "2001:db8::8000:0:0:2": 3,
			"192.0.2.213": 4, "2001:db8::7": 5, "::ffff:192.0.2.3": 6,
			"192.0.2.254": len(table) - 2, "2001:db8::ffff": len(table) - 1,
		} {
			x := netip.MustParseAddr(address)
			if got := root.lookup(x); got != index || got != oracle.LPM(table, x) {
				t.Fatalf("%v winner %d, want %d", x, got, index)
			}
		}
	}
	validate()
	var a, b shape
	a.count(root)
	root.pack()
	b.count(root)
	if a.nodes <= b.nodes || a.rows != b.rows {
		t.Fatal("expected a real path merge", a, b)
	}
	validate()
}
