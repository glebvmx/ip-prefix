//go:build guarded

// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha256"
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

var guardOut = flag.String("guard-out", "", "new directory for skipped-bit measurements")

// Keep the 0.3 packed tree's node and row layouts. A split requires four
// rows and a merged bucket holds at most eight. Removing two consecutive
// edges would need at least 4 + 4 + 1 rows. Check that fact while walking
// the original and packed trees together.
//
// The low byte of depth remains the next split (0..128). Bit 8 holds the
// removed edge's direction. The higher bits count the original parent
// candidates, or zero when this node did not absorb a child.
func annotate(src, packed *bucketNode) int {
	if src == nil && packed == nil {
		return 0
	}
	if src == nil || packed == nil || packed.depth > 128 {
		panic("different branches")
	}
	count, start := 0, 0
	if src.depth != packed.depth {
		dir := 0
		if src.edge[0] == nil {
			dir = 1
		}
		start = len(src.rows)
		if src.depth+1 != packed.depth || src.edge[dir] == nil || src.edge[1-dir] != nil ||
			start < 4 || start >= len(packed.rows) || !slices.Equal(src.rows, packed.rows[:start]) {
			panic("expected one skipped bit")
		}
		packed.depth |= dir<<8 | start<<9
		src = src.edge[dir]
		count++
	}
	if !slices.Equal(src.rows, packed.rows[start:]) {
		panic("different candidates")
	}
	return count + annotate(src.edge[0], packed.edge[0]) + annotate(src.edge[1], packed.edge[1])
}

// A rejected edge still leaves the original parent's candidates in play.
// These rows were inserted before the node split and may match either side.
func candidates(n *bucketNode, x netip.Addr) ([]indexedPrefix, int) {
	split, keep := n.depth&255, n.depth>>9
	if keep != 0 && bit(x, split-1) != n.depth>>8&1 {
		return n.rows[:keep], -1
	}
	return n.rows, split
}

func guardedLookup(n *bucketNode, x netip.Addr) int {
	best, bits := -1, -1
	for n != nil {
		rows, split := candidates(n, x)
		for _, e := range rows {
			if e.p.Contains(x) && (e.p.Bits() > bits || e.p.Bits() == bits && e.index < best) {
				best, bits = e.index, e.p.Bits()
			}
		}
		if split < 0 {
			break
		}
		n = n.edge[bit(x, split)]
	}
	return best
}

func TestGuardedRows(t *testing.T) {
	// Only the first four rows can match on one side of the root.
	// Include both families, ties, host bits, mapped addresses and defaults.
	for _, side := range []int{0, 1} {
		var table []netip.Prefix
		for _, s := range []string{"0.0.0.0/0", "::/0", "192.0.2.177/24", "::ffff:192.0.2.6/120"} {
			table = append(table, netip.MustParsePrefix(s))
		}
		for i := range 128 {
			for _, x := range []netip.Addr{
				netip.AddrFrom4([4]byte{byte(side<<7 | 64), 1, 2, byte(i)}),
				netip.AddrFrom16([16]byte{byte(side<<7 | 32), 15: byte(i)}),
			} {
				p := netip.PrefixFrom(x, 1+i%x.BitLen())
				table = append(table, p, p.Masked())
			}
		}
		tree := model(table)
		tree.pack()
		if annotate(model(table), tree) == 0 || tree.depth>>9 != 4 {
			t.Fatal("expected guarded root")
		}
		for _, p := range table {
			for _, x := range []netip.Addr{p.Addr(), p.Addr().Prev(), p.Addr().Next()} {
				if x.IsValid() {
					if got, want := guardedLookup(tree, x), oracle.LPM(table, x); got != want {
						t.Fatalf("edge %d, %s: winner %d, want %d", side, x, got, want)
					}
				}
			}
		}
	}
}

// The two historical workloads reuse the exact 0.4 spread queries.
// In both new workloads odd and even rows occupy opposite MSB halves.
// Clustered rows also repeat that bit in position one (00 or 11).
func guardFixture(w workload, profile string) ([]netip.Prefix, []netip.Addr, string) {
	raw := w.fixture()
	tab := raw[:w.n*(w.width+1)]
	if profile == w.shape {
		t := decode(tab, w.width)
		return t, spread(t), fmt.Sprintf("%x", sha256.Sum256(tab))
	}
	for i := range w.n {
		j := i * (w.width + 1)
		tab[j] |= byte(i&1) << 7
		if profile == "clustered" {
			tab[j] = tab[j]&0xbf | byte(i&1)<<6
		}
	}
	t := decode(tab, w.width)
	var queries []netip.Addr
	for i := range 128 {
		index := (2*i+1)*w.n/256&^1 | i&1
		x := t[index].Addr()
		b := x.AsSlice()
		b[0] ^= 0x40
		y, ok := netip.AddrFromSlice(b)
		if !ok {
			panic("bad query")
		}
		queries = append(queries, x, y)
	}
	return t, queries, fmt.Sprintf("%x", sha256.Sum256(tab))
}

var guardNames = [...]string{"plain", "packed", "guarded"}
var guardOrder = [...][3]int{{0, 1, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}, {0, 2, 1}, {1, 0, 2}}

func timeGuard(tree *bucketNode, lookup func(*bucketNode, netip.Addr) int, queries []netip.Addr, want uint64) observation {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	var result uint64
	start := time.Now()
	for range lookupCount / len(queries) {
		for _, x := range queries {
			result = result*65599 ^ uint64(lookup(tree, x)+1)
		}
	}
	elapsed := time.Since(start)
	runtime.ReadMemStats(&b)
	if result != want || elapsed <= 0 {
		panic("lookup result or timer mismatch")
	}
	return observation{uint64(elapsed), b.Mallocs - a.Mallocs, b.TotalAlloc - a.TotalAlloc, uint64(b.NumGC - a.NumGC)}
}

type guardRun struct {
	raw, summary, fixtures bytes.Buffer
	replay                 [][]string
	spreadRef              map[string]string
}

func (r *guardRun) run(w workload, profile string) {
	table, queries, input := guardFixture(w, profile)
	name := strings.Replace(w.name(), w.shape, profile, 1)
	if len(queries) != 256 || lookupCount%len(queries) != 0 {
		panic("invalid query batch")
	}
	trees := [3]*bucketNode{model(table), model(table), model(table)}
	trees[1].pack()
	trees[2].pack()
	guards := annotate(trees[0], trees[2])
	lookup := [...]func(*bucketNode, netip.Addr) int{(*bucketNode).lookup, (*bucketNode).lookup, guardedLookup}
	var visits [3]visits
	var high, probeHigh, misses, defaults, checks, exits int
	for _, p := range table {
		high += bit(p.Addr(), 0)
	}
	var wire []byte
	var winners []uint64
	for _, x := range queries {
		wire = append(wire, x.AsSlice()...)
		probeHigh += bit(x, 0)
		winner := oracle.LPM(table, x)
		if winner == -1 {
			misses++
		} else if table[winner].Bits() == 0 {
			defaults++
		}
		winners = append(winners, uint64(winner+1))
		for k, tree := range trees {
			if lookup[k](tree, x) != winner {
				panic(fmt.Sprintf("%s %s %s differs from oracle", name, guardNames[k], x))
			}
		}
		visits[0].count(trees[0], x)
		visits[1].count(trees[1], x)
		for n := trees[2]; n != nil; {
			rows, split := candidates(n, x)
			visits[2].nodes++
			visits[2].rows += len(rows)
			if n.depth>>9 != 0 {
				checks++
			}
			if split < 0 {
				exits++
				break
			}
			n = n.edge[bit(x, split)]
		}
		if visits[2].rows != visits[0].rows {
			panic("guarded lookup inspected a different number of candidates")
		}
	}
	var want, one uint64
	for pass := range lookupCount / len(winners) {
		for _, index := range winners {
			want = want*65599 ^ index
		}
		if pass == 0 {
			one = want
		}
	}
	queryHash := fmt.Sprintf("%x", sha256.Sum256(wire))
	if profile == w.shape && r.spreadRef[name] != fmt.Sprintf("%s,%x", queryHash, one) {
		panic("0.4 spread replay mismatch")
	}
	fmt.Fprintf(&r.fixtures, "%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%s,%s,%x\n",
		name, len(table), high, len(queries), probeHigh, misses, defaults, guards, checks, exits,
		visits[0].nodes, visits[1].nodes, visits[2].nodes, visits[0].rows, visits[1].rows, visits[2].rows, input, queryHash, one)
	if r.replay == nil {
		fmt.Println(name)
		runtime.GC()
		for k, tree := range trees {
			timeGuard(tree, lookup[k], queries, want)
		}
	}
	var ns [3][]float64
	var changes [2][]float64
	var faster [2]int
	for round, order := range guardOrder {
		var elapsed [3]uint64
		for pos, k := range order {
			var m observation
			if r.replay == nil {
				m = timeGuard(trees[k], lookup[k], queries, want)
			} else {
				row := r.replay[0]
				r.replay = r.replay[1:]
				for i, dest := range []*uint64{&m.elapsed, &m.calls, &m.allocated, &m.cycles} {
					v, err := strconv.ParseUint(row[5+i], 10, 64)
					check(err)
					*dest = v
				}
				if m.elapsed == 0 {
					panic("zero duration")
				}
			}
			fmt.Fprintf(&r.raw, "%s,%d,%d,%s,%d,%d,%d,%d,%d,%x\n", name, round+1, pos+1,
				guardNames[k], lookupCount, m.elapsed, m.calls, m.allocated, m.cycles, want)
			elapsed[k] = m.elapsed
			ns[k] = append(ns[k], float64(m.elapsed)/lookupCount)
		}
		for k := range changes {
			changes[k] = append(changes[k], 100*(float64(elapsed[2])/float64(elapsed[k])-1))
			if elapsed[2] < elapsed[k] {
				faster[k]++
			}
		}
	}
	fmt.Fprintf(&r.summary, "%s,%.3f,%.3f,%.3f", name, median(ns[0]), median(ns[1]), median(ns[2]))
	for k, v := range changes {
		mid := median(v)
		fmt.Fprintf(&r.summary, ",%.3f,%.3f,%.3f,%d", mid, v[0], v[len(v)-1], faster[k])
	}
	fmt.Fprintln(&r.summary)
}

func TestGuardedLookup(t *testing.T) {
	r := guardRun{spreadRef: make(map[string]string)}
	dir := *guardOut
	write := dir != ""
	if write {
		if runtime.GOMAXPROCS(0) != 1 || runtime.GOOS != "linux" {
			t.Fatal("record on Linux with GOMAXPROCS=1")
		}
		check(os.Mkdir(dir, 0755))
	} else {
		dir = "guarded"
		r.replay = readCSV("guarded/samples.csv")
		if len(r.replay) != 32*len(guardOrder)*3 {
			t.Fatal("incomplete sample matrix")
		}
	}
	started := time.Now().UTC()
	fmt.Fprintln(&r.raw, "case,round,position,method,operations,elapsed_ns,allocations,allocation_bytes,gc_cycles,timed_hex")
	fmt.Fprintln(&r.fixtures, "case,prefixes,high_rows,queries,high_queries,misses,defaults,guarded_nodes,checks,early_exits,plain_visits,packed_visits,guarded_visits,plain_rows,packed_rows,guarded_rows,table_sha256,query_sha256,one_pass_hex")
	fmt.Fprintln(&r.summary, "case,plain_ns,packed_ns,guarded_ns,vs_plain_pct,min_pct_plain,max_pct_plain,wins_plain,vs_packed_pct,min_pct_packed,max_pct_packed,wins_packed")
	for _, row := range readCSV("latency/samples.csv") {
		if row[1] == "spread" {
			r.spreadRef[row[0]] = row[14] + "," + row[15]
		}
	}
	for _, w := range matrix(false) {
		if w.op == "radix" {
			r.run(w, w.shape)
			if w.shape == "uniform" {
				r.run(w, "balanced")
				r.run(w, "clustered")
			}
		}
	}
	verify := func(name string, data []byte) {
		path := filepath.Join(dir, name)
		if write {
			check(os.WriteFile(path, data, 0644))
		} else {
			got, err := os.ReadFile(path)
			check(err)
			if !bytes.Equal(data, got) {
				t.Fatal("guarded replay mismatch", name)
			}
		}
	}
	var sources string
	for _, file := range []string{"../go.mod", "../oracle/oracle.go", "inputs.go", "packing_test.go", "lookup_latency_test.go", "guarded_test.go", "latency/samples.csv"} {
		sources += file + "_sha256=" + digest(file) + "\n"
	}
	if write {
		exe, err := os.Executable()
		check(err)
		info, err := os.ReadFile("/proc/cpuinfo")
		check(err)
		meta := fmt.Sprintf("started_utc=%s\ngo=%s\narch=%s\nGOMAXPROCS=1\nworker_sha256=%s\n",
			started.Format(time.RFC3339), runtime.Version(), runtime.GOARCH, digest(exe))
		for line := range strings.Lines(string(info)) {
			if strings.HasPrefix(line, "model name") {
				meta += "cpu=" + strings.TrimSpace(strings.SplitN(line, ":", 2)[1]) + "\n"
				break
			}
		}
		verify("environment.txt", []byte(meta+sources))
	} else {
		meta, err := os.ReadFile(filepath.Join(dir, "environment.txt"))
		check(err)
		if !bytes.HasSuffix(meta, []byte(sources)) {
			t.Fatal("source or input mismatch")
		}
	}
	verify("samples.csv", r.raw.Bytes())
	verify("fixtures.csv", r.fixtures.Bytes())
	verify("summary.csv", r.summary.Bytes())
	var manifest string
	for _, file := range []string{"environment.txt", "samples.csv", "fixtures.csv", "summary.csv"} {
		manifest += digest(filepath.Join(dir, file)) + "  " + file + "\n"
	}
	verify("SHA256SUMS", []byte(manifest))
}
