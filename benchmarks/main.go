// SPDX-License-Identifier: Apache-2.0

// Command benchmarks runs each measurement in its own native process on Linux.
package main

import (
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

type sample struct {
	ns, stride, fingerprint uint64
	allocs, bytes, rss      uint64
}

type suite struct {
	goExe, rattle, tracer string
	copy, trace, wire     string
	raw, summary          *os.File
	repeats               int
}

func invoke(path string, args ...string) ([]byte, uint64) {
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), "GOMAXPROCS=1")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		panic(fmt.Errorf("running %s %v: %w", path, args, err))
	}
	return out, uint64(cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss)
}

func (s suite) measure(w workload, bin string) sample {
	args := []string{w.op, strconv.Itoa(w.width), strconv.Itoa(w.n), s.wire}
	goWorker := bin == s.goExe
	if goWorker {
		args = append([]string{"worker"}, args...)
	}
	out, rss := invoke(bin, args...)
	m := sample{rss: rss}
	fields := []any{&m.ns, &m.stride, &m.fingerprint}
	if goWorker {
		fields = append(fields, &m.allocs, &m.bytes)
	}
	if len(bytes.Fields(out)) != len(fields) {
		panic(fmt.Errorf("unexpected benchmark output %q", out))
	}
	_, err := fmt.Fscan(bytes.NewReader(out), fields...)
	check(err)
	if m.ns == 0 || m.stride == 0 {
		panic("empty measurement")
	}
	return m
}

// Only the instrumented copy emits a trace. Rattler reports allocated bytes
// rounded down to KiB per phase, so the recorded byte count is a lower bound.
func heapReport(report string) (uint64, uint64) {
	var probe, phase, heap bool
	var calls, taken uint64
	for _, line := range strings.Split(report, "\n") {
		if strings.HasPrefix(line, "The heap by phase, in KiB") {
			heap = true
		}
		f := strings.Fields(line)
		if len(f) != 5 {
			continue
		}
		switch {
		case !heap && f[4] == "ip_batch" && f[3] == "1":
			phase = true
		case heap && f[4] == "ip_probe":
			probe = f[0] == "1" && f[1] == "4"
		case heap && f[4] == "ip_batch":
			var err error
			calls, err = strconv.ParseUint(f[0], 10, 64)
			check(err)
			taken, err = strconv.ParseUint(f[1], 10, 64)
			check(err)
		}
	}
	if !probe || !phase || !heap {
		panic("incomplete tracer evidence\n" + report)
	}
	return calls, taken * 1024
}

func (s suite) run(w workload) {
	wire := w.fixture()
	check(os.WriteFile(s.wire, wire, 0600))
	digest := sha256.Sum256(wire)
	// Use a traced run for the heap counters and a native warm-up for each
	// language. A new trace must exist even if the process dies early.
	if err := os.Remove(s.trace); err != nil && !os.IsNotExist(err) {
		panic(err)
	}
	trace := s.measure(w, s.copy)
	report, _ := invoke(s.tracer, "report", s.trace, "100")
	allocs, taken := heapReport(string(report))
	if w.op == "format" && allocs < uint64(w.n) {
		panic("the allocation probes missed formatted strings")
	}
	expected := s.measure(w, s.goExe).fingerprint
	if expected != trace.fingerprint || expected != s.measure(w, s.rattle).fingerprint {
		panic("warm-up or traced result disagrees with Go")
	}
	var goSamples, rtSamples []sample
	for i := 0; i < s.repeats; i++ {
		var g, r sample
		if i%2 == 0 {
			g, r = s.measure(w, s.goExe), s.measure(w, s.rattle)
		} else {
			r, g = s.measure(w, s.rattle), s.measure(w, s.goExe)
		}
		if g.fingerprint != expected || r.fingerprint != expected || r.stride != trace.stride {
			panic("native result or prefix size changed")
		}
		r.allocs, r.bytes = allocs, taken
		goSamples = append(goSamples, g)
		rtSamples = append(rtSamples, r)
	}
	for _, group := range []struct {
		lang    string
		samples []sample
	}{{"go", goSamples}, {"rattler", rtSamples}} {
		count := float64(w.operations())
		for i, m := range group.samples {
			_, err := fmt.Fprintf(s.raw, "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%x,%x\n",
				w.name(), group.lang, i+1, w.n, w.operations(), m.ns, m.allocs, m.bytes, m.stride, m.rss, m.fingerprint, digest)
			check(err)
		}
		ns, allocN, allocB, rss := series(group.samples)
		med := ns[len(ns)/2] / count
		_, err := fmt.Fprintf(s.summary, "%s,%s,%.3f,%.3f,%.3f,%.3f,%.6f,%.6f,%d,%.0f\n",
			w.name(), group.lang, med, ns[0]/count, ns[len(ns)-1]/count, 1e9/med,
			allocN/count, allocB/count, group.samples[0].stride, rss)
		check(err)
	}
}

func series(samples []sample) ([]float64, float64, float64, float64) {
	var ns, calls, sizes, rss []float64
	for _, m := range samples {
		ns = append(ns, float64(m.ns))
		calls = append(calls, float64(m.allocs))
		sizes = append(sizes, float64(m.bytes))
		rss = append(rss, float64(m.rss))
	}
	for _, a := range [][]float64{ns, calls, sizes, rss} {
		slices.Sort(a)
	}
	half := len(samples) / 2
	return ns, calls[half], sizes[half], rss[half]
}

func writeHeader(path string, header string) *os.File {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	check(err)
	_, err = fmt.Fprintln(f, header)
	check(err)
	return f
}

func digest(path string) string {
	b, err := os.ReadFile(path)
	check(err)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func main() {
	if len(os.Args) == 6 && os.Args[1] == "worker" {
		goWorker(os.Args[2:])
		return
	}
	var s suite
	flag.StringVar(&s.rattle, "rattle", "bazel-bin/bench_rt/bench_rt", "Rattler baseline runner")
	flag.StringVar(&s.tracer, "tracer", "", "Rattler tools/tracer executable")
	flag.IntVar(&s.repeats, "repeats", 5, "odd number of paired samples")
	filter := flag.String("filter", "", "restrict workload names to a substring")
	out := flag.String("out", "", "new output directory")
	quick := flag.Bool("quick", false, "short smoke matrix")
	flag.Parse()
	if runtime.GOOS != "linux" || *out == "" || s.tracer == "" || s.repeats < 1 || s.repeats%2 == 0 {
		log.Fatal("use Linux, -out, -tracer and a positive odd -repeats")
	}
	var err error
	s.goExe, err = os.Executable()
	check(err)
	work, err := os.MkdirTemp("", "ip-bench-")
	check(err)
	defer os.RemoveAll(work)
	s.copy = filepath.Join(work, "count")
	s.trace = filepath.Join(work, "heap.trace")
	s.wire = filepath.Join(work, "input")
	check(os.Mkdir(*out, 0755))
	s.raw = writeHeader(filepath.Join(*out, "samples.csv"),
		"case,language,pair,prefixes,operations,ns,allocations,allocation_bytes_lower_bound,prefix_bytes,peak_rss_kib,result_hex,input_sha256")
	s.summary = writeHeader(filepath.Join(*out, "summary.csv"),
		"case,language,median_ns_per_op,min_ns_per_op,max_ns_per_op,ops_per_sec,allocs_per_op,bytes_per_op_lower_bound,prefix_bytes,median_peak_rss_kib")
	var cpu string
	info, err := os.ReadFile("/proc/cpuinfo")
	check(err)
	for _, line := range strings.Split(string(info), "\n") {
		if strings.HasPrefix(line, "model name") {
			cpu = strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
			break
		}
	}
	meta := fmt.Sprintf("started_utc=%s\ngo=%s\narch=%s\ncpu=%s\nGOMAXPROCS=1\nrepeats=%d\nquick=%t\nfilter=%s\ngo_worker_sha256=%s\nrunner_sha256=%s\ntracer_sha256=%s\nprobes_sha256=%s\n",
		time.Now().UTC().Format(time.RFC3339), runtime.Version(), runtime.GOARCH, cpu, s.repeats, *quick, *filter,
		digest(s.goExe), digest(s.rattle), digest(s.tracer), digest("benchmarks/probes.txt"))
	check(os.WriteFile(filepath.Join(*out, "environment.txt"), []byte(meta), 0644))
	invoke(s.tracer, "instrument", s.rattle, s.copy, s.trace, "benchmarks/probes.txt")
	check(os.Chmod(s.copy, 0700))
	runs := 0
	for _, w := range matrix(*quick) {
		if strings.Contains(w.name(), *filter) {
			log.Println(w.name())
			s.run(w)
			runs++
		}
	}
	check(s.raw.Close())
	check(s.summary.Close())
	if runs == 0 {
		panic("empty matrix")
	}
	log.Println("completed", runs, "pairs of workloads")
}
