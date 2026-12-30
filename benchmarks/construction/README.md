# Index construction and unary node packing

This study uses the exact 16 [indexed workloads](../README.md#indexed-workloads)
from 0.2, down to the ordered queries and SHA-256 of the input bytes.
The linear Go oracle supplies the expected result. It needs no index.
Compare steady-state lookup times in the [original matrix](../results/summary.csv).

[Build times and allocation medians](summary.csv) · [All 240 runs](samples.csv) ·
[Tree shapes](shapes.csv) · [Environment and pins](environment.txt) · [Digests](SHA256SUMS)

## Findings at one million prefixes

Construction time is the median of five executions in milliseconds.
Allocation counts apply to the Rattler build. The last two columns come
from the structural model.

| Fixture | Rattler ms | Go model ms | Go including packing ms | Calls | Nodes before → after | Projected saving |
|---|---:|---:|---:|---:|---:|---:|
| IPv4 uniform | 2165 | 492 | 488 | 628,735 | 314,368 → 284,563 | 2.59% |
| IPv4 nested | 2249 | 508 | 519 | 629,243 | 314,622 → 284,701 | 2.59% |
| IPv6 uniform | 2211 | 382 | 414 | 628,599 | 314,300 → 284,535 | 2.58% |
| IPv6 nested | 2198 | 425 | 445 | 628,583 | 314,292 → 284,624 | 2.57% |

Packing removed 9.44–9.51% of nodes, yet it saved only about 1.43 MB
in the projected Rattler layout. Most entries still need storage and
merging two buckets often doubles the destination's capacity. In the Go
experiment, cumulative allocations increased from about 65.4 MB to
75.0 MB during construction. The timings overlap across repetitions.
These results favor retaining the proven implementation until a design
demonstrates a larger saving or a lookup improvement. The
[follow-up study](../latency/README.md) measures packed lookup latency.

## What is measured

- **rattler** calls [the public constructor](../../radix/src/lib.rt) in
  [a separate baseline executable](../../bench_rt/construction/src/main.rt).
  The timer excludes input decoding, queries and index destruction. An
  untimed tracer copy records positive-size allocation calls once per fixture
  using the same [calibrated probes](../probes.txt) as the lookup study.
  These counts accompany all five native samples. Requested bytes are
  rounded down to a whole KiB, including the full size of any reallocation.
- **go-model** replays the bucket and branching rules in a
  [test-only Go model](../packing_test.go). **go-packed** times the same
  construction plus bottom-up packing. A parent with exactly one child can
  absorb that child if at most eight entries remain in the combined bucket.
  The split uses the deeper node's bit position. All candidates retain their
  addresses, lengths and original indices. Lookup checks full membership
  even if the query differs in a skipped bit. Equal lengths prefer the lowest
  index. The packed model remains an experiment outside the library and
  outside the AnTT claim.
- Each Go worker reads `runtime.MemStats` around the timed interval. Both
  runtimes report cumulative requests. These exclude input decoding and
  include temporary allocations during construction. Linux reports peak RSS
  in KiB for the entire child, including input, runtime and query verification.
  The recorder generates fixtures and evaluates the linear oracle in a
  separate process. Memory inherited at fork can still set an RSS floor for
  small samples. RSS differences on those rows are unreliable.
- After a warm-up for each method, the recorder rotates their order across
  five repetitions. Each observation gets a fresh process. Times are
  nanoseconds for one complete index, measured on a shared host. Go uses
  its usual optimizations and Rattler uses the baseline compiler profile for
  tracing. The model uses Go's own data layout and allocator. Treat its
  timings as observations about this experiment.

## How the structural estimate works

The Rattler runner reports a node size of 48 bytes and an indexed row size
of 32 bytes. The [pinned vector implementation](https://github.com/glebvmx/rattler/blob/625e6aad8840fc38b11b022cb30f152ca87b94c8/rattle/library/alloc/src/vec/buffer.rt#L211-L232)
starts these buffers at four slots and doubles them when a fifth row arrives.
For `N` nonempty nodes and `B` buckets larger than four, the projected
storage in this layout is `48*N + 32*4*(N+B)` bytes. That includes the root
and spare capacity. It omits allocator metadata, fragmentation and input
storage. The same calculation on the packed shape assumes the same node
and entry layout with a maximum of eight rows per bucket.

The root is returned by value. Each of the other nodes needs a box.
The recorder checks that the real constructor's tracer reports exactly
`2*N - 1 + B` allocations. Its measured bytes must match the projected
storage minus the root plus `32*4*B` for replaced buffers, rounded down to KiB.
The checks constrain the model through observed totals. They do not prove
that every internal pointer corresponds to the simulated tree.

## Reproduction

Use the [pinned stand environment](../../ci/README.md) and run from the
repository root. Choose an available logical CPU and an executable
temporary filesystem. The recorded run used CPU 10. The overlay selects
the 0.3 recorder's original source list by omitting the subsequent lookup
experiment from this one build. Leave it off regular tests.

```bash
set -euo pipefail
ci/bazel //bench_rt/construction:construction @rattle//tools/tracer:tracer
for program in bench_rt/construction/construction external/rattle+/tools/tracer/tracer; do
    cmp "bazel-bin/$program" "bazel-bin/$program.verdict"
    grep -F "  bazel-bin/$program.verdict" ci/stand/proofs.sha256 | sha256sum --strict -c -
done
work=$(mktemp -d)
go test -c -trimpath -buildvcs=false -overlay=benchmarks/latency/omit-latency.json \
    -o "$work/worker" ./benchmarks
grep -Fx "worker_sha256=$(sha256sum "$work/worker" | cut -d' ' -f1)" benchmarks/construction/environment.txt
GOMAXPROCS=1 nice -n 5 taskset -c 10 "$work/worker" record "$work/results"
(cd "$work/results" && sha256sum environment.txt samples.csv shapes.csv summary.csv > SHA256SUMS)
```

The test-only recorder refuses to overwrite an output directory.
[The replay test](../construction_data_test.go) runs in `go test ./benchmarks`.
It checks the committed files, derives the shapes again, compares every
model query with linear Go and checks all sample fingerprints against
the 0.2 lookup run. Every native run, including the tracer copy, must
match the oracle's rolling fingerprint over the winning indices. Those
fingerprints are a regression check with possible collisions. The actual
library's stronger equivalence guarantee is in [the proof inventory](../../PROOFS.md).
