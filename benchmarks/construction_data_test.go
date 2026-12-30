// SPDX-License-Identifier: Apache-2.0

package main

import (
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Replay each topology and all lookup queries without running any timing code.
func TestConstructionEvidence(t *testing.T) {
	read := func(file string) string {
		b, err := os.ReadFile(file)
		check(err)
		return string(b)
	}
	records := func(file string) [][]string {
		rows, err := csv.NewReader(strings.NewReader(read(file))).ReadAll()
		check(err)
		return rows[1:]
	}
	meta := read("construction/environment.txt")
	pins := read("../ci/stand/proofs.sha256")
	for _, s := range []string{"constructor_sha256=", "tracer_sha256="} {
		path := "bazel-bin/bench_rt/construction/construction.verdict"
		if s == "tracer_sha256=" {
			path = "bazel-bin/external/rattle+/tools/tracer/tracer.verdict"
		}
		_, rest, found := strings.Cut(meta, s)
		pin, _, _ := strings.Cut(rest, "\n")
		if !found || len(pin) != 64 || !strings.Contains(pins, pin+"  "+path+"\n") {
			t.Fatal("unknown tool", path)
		}
	}
	if !strings.Contains(meta, "reference_samples_sha256="+digest("results/samples.csv")+"\n") ||
		!strings.Contains(meta, "probes_sha256="+digest("probes.txt")+"\n") {
		t.Fatal("inputs changed")
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(read("construction/SHA256SUMS")), "\n") {
		sum, file, ok := strings.Cut(line, "  ")
		if !ok || seen[file] || !slices.Contains([]string{"samples.csv", "shapes.csv", "summary.csv", "environment.txt"}, file) ||
			digest("construction/"+file) != sum {
			t.Fatal("file checksum", line)
		}
		seen[file] = true
	}
	if len(seen) != 4 {
		t.Fatal("incomplete checksum manifest")
	}
	ref := map[string]string{}
	for _, row := range records("results/samples.csv") {
		if strings.HasPrefix(row[0], "radix-") && row[1] == "go" {
			ref[row[0]] = row[10] + "," + row[11]
		}
	}
	samples, summary, shapes := records("construction/samples.csv"), records("construction/summary.csv"), records("construction/shapes.csv")
	if len(shapes) != 16 || len(samples) != 16*len(methods)*repeats || len(summary) != 16*len(methods) {
		t.Fatal("truncated matrix")
	}
	parse := func(x string) uint64 { v, e := strconv.ParseUint(x, 10, 64); check(e); return v }
	for _, w := range matrix(false) {
		if w.op != "radix" {
			continue
		}
		wire := w.fixture()
		expected, raw, compact := topology(w, wire)
		key := fmt.Sprintf("%x,%x", expected, sha256.Sum256(wire))
		if ref[w.name()] != key {
			t.Fatal("differs from paired Go lookup", w.name())
		}
		// Rattler's measured sizes are pinned to this Linux amd64 revision.
		const node, row = 48, 32
		want := fmt.Sprintf("%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d", w.name(), raw.rows, node, row, raw.nodes, raw.unary, raw.large, compact.nodes, compact.large, raw.storage(node, row), compact.storage(node, row))
		if strings.Join(shapes[0], ",") != want {
			t.Fatal("structural replay", w.name())
		}
		shapes = shapes[1:]
		groups := map[string][]sample{}
		for i := 0; i < repeats; i++ {
			for j := range methods {
				m := methods[(i+j)%len(methods)]
				r := samples[0]
				samples = samples[1:]
				if r[0] != w.name() || r[1] != m || parse(r[2]) != uint64(i+1) || parse(r[3]) != uint64(w.n) || parse(r[4]) != uint64(w.operations()) || strings.Join(r[9:], ",") != key {
					t.Fatal("sample identity", r)
				}
				s := sample{ns: parse(r[5]), allocs: parse(r[6]), bytes: parse(r[7]), rss: parse(r[8])}
				if s.ns == 0 || s.allocs == 0 || s.bytes == 0 || s.rss == 0 {
					t.Fatal("empty measurement", r)
				}
				if m == "rattler" && (s.allocs != uint64(2*raw.nodes-1+raw.large) || s.bytes != uint64(raw.storage(node, row)-node+4*raw.large*row)/1024*1024) {
					t.Fatal("allocator mismatch", r)
				}
				groups[m] = append(groups[m], s)
			}
		}
		for _, m := range methods {
			if strings.Join(summary[0], ",") != buildSummary(w.name(), m, groups[m]) {
				t.Fatal("wrong summary", w.name(), m)
			}
			summary = summary[1:]
		}
	}
}
