// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glebvmx/rattler-ip/oracle"
)

// The experimental implementations and recorder are available exclusively
// in the test binary. Ordinary tests never start a measurement.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "record" {
		record(os.Args[2])
		return
	}
	if len(os.Args) == 5 && (os.Args[1] == "go-model" || os.Args[1] == "go-packed") {
		modelWorker(os.Args[1:])
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "prepare" {
		// Linux wait4 can include memory inherited at fork. Build the oracle
		// table in its own process so it cannot set a floor for later workers.
		for _, w := range matrix(false) {
			if w.op == "radix" && w.name() == os.Args[2] {
				b := w.fixture()
				check(os.WriteFile(os.Args[3], b, 0600))
				h, a, p := topology(w, b)
				fmt.Println(digest(os.Args[3]), h, a.rows, a.nodes, a.unary, a.large, p.nodes, p.large)
				return
			}
		}
		panic("unknown fixture")
	}
	os.Exit(m.Run())
}

func modelWorker(args []string) {
	width, e := strconv.Atoi(args[1])
	check(e)
	n, e := strconv.Atoi(args[2])
	check(e)
	b, e := os.ReadFile(args[3])
	check(e)
	data := decode(b, width)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	root := model(data[:n])
	if args[0] == "go-packed" {
		root.pack()
	}
	elapsed := time.Since(start).Nanoseconds()
	runtime.ReadMemStats(&after)
	var hash uint64
	for _, q := range data[n:] {
		hash = hash*65599 ^ uint64(root.lookup(q.Addr())+1)
	}
	fmt.Println(elapsed, after.Mallocs-before.Mallocs, after.TotalAlloc-before.TotalAlloc, hash)
}

func topology(w workload, b []byte) (uint64, shape, shape) {
	rows := decode(b, w.width)
	table, qs := rows[:w.n], rows[w.n:]
	matches := make([]int, len(qs))
	var hash uint64
	for i, q := range qs {
		matches[i] = oracle.LPM(table, q.Addr())
		hash = hash*65599 ^ uint64(matches[i]+1)
	}
	root := model(table)
	var raw, packed shape
	inspect := func(s *shape) {
		s.count(root)
		for i, q := range qs {
			if root.lookup(q.Addr()) != matches[i] {
				panic("index disagrees with linear oracle")
			}
		}
	}
	inspect(&raw)
	root.pack()
	inspect(&packed)
	if raw.rows != packed.rows || raw.nodes < packed.nodes {
		panic("inconsistent tree shape")
	}
	return hash, raw, packed
}

const constructor = "bazel-bin/bench_rt/construction/construction"
const tracer = "bazel-bin/external/rattle+/tools/tracer/tracer"
const probes = "benchmarks/probes.txt"
const repeats = 5

var methods = []string{"rattler", "go-model", "go-packed"}

func buildSummary(name, method string, group []sample) string {
	ns, calls, sizes, rss := series(group)
	return fmt.Sprintf("%s,%s,%.0f,%.0f,%.0f,%.0f,%.0f,%.0f", name, method, ns[len(ns)/2], ns[0], ns[len(ns)-1], calls, sizes, rss)
}

func record(dir string) {
	if runtime.GOOS != "linux" || runtime.GOMAXPROCS(0) != 1 {
		panic("use Linux with GOMAXPROCS=1")
	}
	exe, e := os.Executable()
	check(e)
	check(os.Mkdir(dir, 0755))
	work, e := os.MkdirTemp("", "construction-")
	check(e)
	defer os.RemoveAll(work)
	traced, trace, input := filepath.Join(work, "traced"), filepath.Join(work, "heap.trace"), filepath.Join(work, "input")
	invoke(tracer, "instrument", constructor, traced, trace, probes)
	check(os.Chmod(traced, 0700))
	meta := writeHeader(filepath.Join(dir, "environment.txt"), "started_utc="+time.Now().UTC().Format(time.RFC3339))
	info, e := os.ReadFile("/proc/cpuinfo")
	check(e)
	for _, line := range strings.Split(string(info), "\n") {
		if strings.HasPrefix(line, "model name") {
			fmt.Fprintln(meta, "cpu="+strings.TrimSpace(strings.SplitN(line, ":", 2)[1]))
			break
		}
	}
	fmt.Fprintf(meta, "go=%s\narch=%s\nGOMAXPROCS=1\nrepeats=%d\nconstructor_sha256=%s\ntracer_sha256=%s\nprobes_sha256=%s\nworker_sha256=%s\nreference_samples_sha256=%s\n",
		runtime.Version(), runtime.GOARCH, repeats, digest(constructor), digest(tracer), digest(probes), digest(exe), digest("benchmarks/results/samples.csv"))
	check(meta.Close())
	samples := writeHeader(filepath.Join(dir, "samples.csv"), "case,method,repeat,prefixes,queries,build_ns,allocations,allocation_bytes_lower_bound,peak_rss_kib,result_hex,input_sha256")
	shapes := writeHeader(filepath.Join(dir, "shapes.csv"), "case,stored_rows,node_bytes,entry_bytes,nodes,unary,buckets_over_four,packed_nodes,packed_buckets_over_four,model_bytes,packed_model_bytes")
	summary := writeHeader(filepath.Join(dir, "summary.csv"), "case,method,median_build_ns,min_build_ns,max_build_ns,median_allocations,median_allocation_bytes_lower_bound,median_peak_rss_kib")
	for _, w := range matrix(false) {
		if w.op != "radix" {
			continue
		}
		log.Println(w.name())
		prepared, _ := invoke(exe, "prepare", w.name(), input)
		var expected uint64
		var sum string
		var orig, compact shape
		_, e = fmt.Fscan(bytes.NewReader(prepared), &sum, &expected, &orig.rows, &orig.nodes, &orig.unary, &orig.large, &compact.nodes, &compact.large)
		check(e)
		args := []string{strconv.Itoa(w.width), strconv.Itoa(w.n), input}
		var node, entry int
		var calls, allocated uint64
		measure := func(method string) sample {
			path := method
			params := args
			if method == "go-model" || method == "go-packed" {
				path = exe
				params = append([]string{method}, args...)
			} else if method == "rattler" {
				path = constructor
			}
			out, rss := invoke(path, params...)
			s := sample{rss: rss}
			var a, b uint64
			if len(bytes.Fields(out)) != 4 {
				panic("bad worker output")
			}
			_, err := fmt.Fscan(bytes.NewReader(out), &s.ns, &a, &b, &s.fingerprint)
			check(err)
			if s.ns == 0 || s.fingerprint != expected {
				panic("wrong construction fingerprint or time")
			}
			switch path {
			case traced:
				node, entry = int(a), int(b)
			case exe:
				s.allocs, s.bytes = a, b
			default:
				if int(a) != node || int(b) != entry {
					panic("layout mismatch")
				}
				s.allocs, s.bytes = calls, allocated
			}
			return s
		}
		if err := os.Remove(trace); err != nil && !os.IsNotExist(err) {
			panic(err)
		}
		measure(traced)
		report, _ := invoke(tracer, "report", trace, "100")
		calls, allocated = heapReport(string(report))
		// Every node gets a buffer and every non-root node gets a box.
		// A fifth entry doubles the initial four slots, counting the full request.
		wantCalls := uint64(2*orig.nodes - 1 + orig.large)
		wantBytes := uint64(orig.storage(node, entry) - node + 4*orig.large*entry)
		if wantCalls != calls || wantBytes/1024*1024 != allocated {
			panic(fmt.Sprintf("model predicts %d calls / %d bytes, observed %d / %d\n%s", wantCalls, wantBytes, calls, allocated, report))
		}
		_, e = fmt.Fprintf(shapes, "%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", w.name(), orig.rows, node, entry, orig.nodes, orig.unary, orig.large, compact.nodes, compact.large, orig.storage(node, entry), compact.storage(node, entry))
		check(e)
		for _, method := range methods {
			measure(method)
		}
		groups := make(map[string][]sample)
		for k := 0; k < repeats; k++ {
			for offset := range methods {
				method := methods[(offset+k)%len(methods)]
				s := measure(method)
				groups[method] = append(groups[method], s)
				_, e = fmt.Fprintf(samples, "%s,%s,%d,%d,%d,%d,%d,%d,%d,%x,%s\n", w.name(), method, k+1, w.n, w.operations(), s.ns, s.allocs, s.bytes, s.rss, expected, sum)
				check(e)
			}
		}
		for _, method := range methods {
			_, e = fmt.Fprintln(summary, buildSummary(w.name(), method, groups[method]))
			check(e)
		}
	}
	check(samples.Close())
	check(shapes.Close())
	check(summary.Close())
	log.Println("construction matrix complete")
}
