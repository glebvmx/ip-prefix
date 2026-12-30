# Paired IPv4 and IPv6 benchmarks

From the repository root, use the pinned Rattler toolchain on a quiet Linux
amd64 host with an executable temporary directory. Run the standard verification
first. Build the benchmark targets once, or reuse the verified outputs if the
stand has them. The existing Bazel wrapper takes the same environment variables
as the library build.

```sh
ci/bazel //bench_rt:bench_rt @rattle//tools/tracer:tracer
# Resolve the tracer path from the external repository's Bazel output.
TRACER=$(find -L bazel-bin/external -path '*/tools/tracer/tracer' -type f -print -quit)
test -x "$TRACER"
go run ./benchmarks -tracer "$TRACER" -out "$TMPDIR/ip-results"
```

Use a new output directory for each independent measurement. To check the
pipeline quickly, add `-quick -repeats 1`. To inspect one scenario use a
substring such as `-filter lpm-v6-nested-1000000`. A smoke run or filtered
result cannot stand in for the full matrix.

## Inputs and checks

The generator in [inputs.go](inputs.go) starts a PCG stream with a fixed seed
for each family. Both native processes receive the same file. Each record is
4 or 16 network-order address bytes and an unsigned byte for the bit count.
Both lookup modes append queries. Each raw observation records the input SHA-256.

| Case | Operation |
|---|---|
| parse, format | Parse one canonical address or create its string |
| binary | Convert one network-order byte slice into a typed address |
| mask | Return a prefix with host bits zeroed |
| contains, overlaps, intersection | Test a pair or return its intersection |
| aggregate | Aggregate a whole table of shuffled-address sibling groups with duplicates |
| lpm | Look up one address with a linear scan in both languages |
| radix | Look up one address with a prebuilt Rattler index and the linear Go reference |

Each family uses 32,768 scalar rows covering every legal prefix length. Pairs
alternate equal addresses and addresses with a different high bit. The four
table sizes are 1,000, 10,000, 100,000 and 1,000,000 prefixes. Uniform tables
use host routes and alternate hits with misses. Nested tables contain the
default route, a chain through every length and a mix of more-specific
prefixes. Half the queries then fall back to the default. Each lookup batch
has at least eight queries.

The Go side uses `net/netip` and the independent [oracle](../oracle/oracle.go).
The Rattler side calls the public library. Aggregation changes caller-owned
memory in Rattler. The Go reference allocates an interval table and output
slice. Both include the algorithm's internal work. Loading the input and
constructing each initial table are outside the clock interval.

The harness requires a matching result fingerprint for the traced run,
both warm-ups and every measured pair. LPM fingerprints include the selected
indices in query order. Aggregation fingerprints include every output network
and bit count, outside the timed region. Short scalar checksums consume the
results inside the loop. These guards complement the differential tests.
They do not establish a proof of correctness.

## Reading the measurements

- `samples.csv` contains five alternating pairs per case. `summary.csv` gives
  median, minimum and maximum ns/op, throughput, allocations, bytes, prefix
  stride and peak RSS. The aggregation unit is a complete table. Divide its
  ns/op by the number of input rows for a per-input-prefix cost.
- Each timed child is a fresh native process. Wall time comes from the loop
  inside that process, excluding startup, IPC, fixture generation and file
  reads. The Go child uses one logical processor. Warm-up children prime
  the host's caches. They do not retain process-local state.
- `prefix_bytes` is the native array stride. Multiply by the row count for
  table storage. Peak RSS in KiB is the high-water mark of the whole child
  reported by Linux. It also includes the fixture, runtime, code, temporary
  memory and results.
- Go counts the changes in `runtime.MemStats.Mallocs` and `TotalAlloc` around
  the batch. The Rattler baseline backend keeps allocator calls visible to
  [Rattler's tracer](https://github.com/glebvmx/rattler/blob/625e6aad8840fc38b11b022cb30f152ca87b94c8/rattle/tools/tracer/README.md).
  The baseline profile trades compiler optimization for observable calls.
  Compare these specific builds only.
- A separate instrumented copy runs once per case. Its times and RSS are
  discarded. The probe counts positive-size requests including reallocations.
  Each trace must show one 4 KiB calibration allocation and the measured
  phase. Only the batch phase contributes to the reported count. The tracer
  rounds the batch's allocated bytes down to KiB. The resulting lower bound
  differs by less than 1,024 bytes per batch. A zero records no observed
  allocation calls. The tracer [ranks only positive traffic](https://github.com/glebvmx/rattler/blob/625e6aad8840fc38b11b022cb30f152ca87b94c8/rattle/tools/tracer/src/report.rt#L51-L60)
  in the [heap table](https://github.com/glebvmx/rattler/blob/625e6aad8840fc38b11b022cb30f152ca87b94c8/rattle/tools/tracer/src/report/tables.rt#L63-L87).
  The harness requests 100 rows for two named phases and treats a missing
  heap row for the confirmed batch as zero. Only aggregate counts are
  retained. Rattler samples reuse that trace's counts for all pairs.
  The instrumented copy has no machine-code correctness theorem.
- `environment.txt` identifies the CPU, Go runtime, executables and probe
  list. Keep it with both CSV files and the release verification manifest.
  Only a process exiting successfully after the entire matrix counts as a run.

## Indexed workloads

The 0.2 matrix has 54 cases, including 16 matched pairs of `lpm` and
`radix` cases. Each pair has byte-identical table and query fixtures.
The public job compares their input digests and result fingerprints.
The Go column is the same independent linear oracle in both cases.
The radix timer and heap phase exclude construction. Peak RSS includes
the input, prefix table and live index. The prefix stride alone cannot
measure index memory. Million-row batches have eight queries, so small
indexed latencies are sensitive to clock and cache effects. Results
come from a shared host. They should not be used as latency guarantees.

## Building the index

[Construction measurements and node packing](construction/README.md)
reuse all 16 indexed fixtures. They isolate the cost of `Radix::new`
from query execution. The separate experiment leaves the 0.2 lookup
measurements, runner and input hashes unchanged.

## Looking up addresses after packing

[Paired lookup measurements](latency/README.md) compare the original and
packed Go models on prebuilt indexes. The experiment keeps the same 16
lookup fixtures and adds a separate wider query stream for each one.
It leaves the production index and the prior measurements unchanged.

## Skipped bits

The [guarded lookup study](guarded/README.md) compares three Go models
on 32 synthetic tables of up to one million prefixes. It checks the
original winning index against linear search, records candidate counts
and measures warm lookups across four route distributions. The published
Rattler index and its proof of equivalence are unchanged.

## Packet path

The [IPv6 relay measurements](relay/README.md) cover native fragmentation,
one hop, external CE marking and reassembly for zero, four and seven
extension headers. The packet timer excludes route lookup.
