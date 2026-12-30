# Lookup cost of packing unary nodes

The [construction experiment](../construction/README.md) found a projected
storage reduction of about 2.6% at one million prefixes. This experiment
measures lookup cost for the same two **Go test models**. The public
Rattler implementation continues to use its verified binary tree.

[Paired statistics](summary.csv) · [Raw observations](samples.csv) ·
[Environment and source pins](environment.txt) · [SHA-256](SHA256SUMS)

## Findings

The plain tree was faster in 255 of 256 pairs. The Go runtime recorded
zero allocations and zero GC cycles across all 512 timed batches
(65,536,000 lookups). At one million prefixes, the medians in ns per
lookup and the paired changes were as follows.

| Fixture | Original plain | Original packed | Change | Spread plain | Spread packed | Change |
|---|---:|---:|---:|---:|---:|---:|
| IPv4 uniform | 232.0 | 431.3 | +88.5% | 338.1 | 484.4 | +42.6% |
| IPv4 nested | 218.3 | 446.9 | +105.6% | 324.8 | 488.9 | +49.7% |
| IPv6 uniform | 291.1 | 573.4 | +94.2% | 351.1 | 564.1 | +61.6% |
| IPv6 nested | 266.2 | 503.3 | +89.0% | 438.2 | 614.4 | +37.4% |

The [generator](../inputs.go) clears the high address bit of every
table row. Half of each query stream sets it. The plain tree can stop at
the root for those queries. Packing the root with its only child skips
that early exit. For example, one pass of the spread queries on the
million-row uniform IPv4 table visited 2,598 nodes and inspected 10,206
candidates before packing, then 4,644 nodes and 19,452 candidates after.
Both models returned the same original row for each query, including
defaults, and agreed on misses.

These results favor retaining the checked binary tree. They apply to
these particular Go models, the high-bit split and the warm query mix.
A different route distribution or a design that checks skipped bits
before descending would need separate measurements. The public Rattler
lookup timings remain in the [original matrix](../results/summary.csv).

## Workloads and safeguards

[The recorder](../lookup_latency_test.go) calls the existing
[model and packing routine](../packing_test.go) on the same 16 ordered
tables used in 0.2 and 0.3, covering IPv4 and IPv6, both shapes, and
1,000 through 1,000,000 rows. It checks the two trees against the published
[shape counts](../construction/shapes.csv) before timing. Packing merges
unary edges, retains the original candidates and advances to the deeper
split position. The full prefix check still rejects a wrong skipped bit.

- **Original** reuses the ordered queries from the paired Rattler and Go
  [lookup matrix](../results/samples.csv). The SHA-256 of the complete
  input and the rolling fingerprint of winning indices must agree with
  the historical Go reference. At one million prefixes this stream
  contains only eight queries.
- **Spread** uses the same table. It selects the source address at the
  midpoint of each of 128 equally spaced intervals of the input order,
  then pairs that address with a copy whose high bit is set. The second
  query misses on uniform tables and takes the default on nested tables.
  This is a separate deterministic sensitivity check. Addresses can repeat.
- Every query in both streams is compared directly with the original index
  selected by the [linear Go oracle](../../oracle/oracle.go). The recorded
  query hash covers the concatenated network-order addresses. The fixture
  hash always identifies the full original table and original query input.
  A separate test combines both families, mapped IPv6, host bits, ties,
  defaults, more specific routes and real path merges.

## Timing and interpretation

Both indexes live in the same process. The recorder builds, packs, counts
and checks them before timing. It runs the garbage collector and warms
each model with a full batch before the eight measured pairs per stream.
The first model alternates between pairs. Each batch performs 128,000
lookups by repeating the entire query sequence. Its timed loop includes
the rolling hash of all selected indices. The expected hash is computed
from the oracle answers outside the clock interval. The raw file retains
elapsed nanoseconds, allocations, bytes and GC cycle deltas from the Go
runtime. Times exclude counter reads, build costs, packing and validation.

Each reported time is the median of eight **batch averages** in ns per
lookup. For each adjacent pair, the change is
`100 × (packed time / plain time − 1)`. A positive value is slower.
The summary gives the median and range of those paired changes, plus
the number of pairs won by packing. Median changes can differ from the
ratio of the two time medians. Node visits and candidates inspected are
counted separately over one complete pass. These are warm repeated
lookups on a shared host. The experiment gives no cold-cache or tail
latency guarantee and establishes no theorem for the packed model.

## Reproduction

Use the [pinned stand environment](../../ci/README.md), an executable
temporary filesystem and an available logical CPU. CPU 10 was used here.
Run from the repository root with Go 1.27.5.

```bash
set -euo pipefail
work=$(mktemp -d)
go test -c -trimpath -buildvcs=false -o "$work/worker" ./benchmarks
(cd benchmarks && GOMAXPROCS=1 nice -n 5 taskset -c 10 "$work/worker" \
    -test.run '^TestPackedLookup$' -lookup-out="$work/results")
(cd "$work/results" && sha256sum --strict -c SHA256SUMS)
go test -count=1 ./benchmarks
```

The recorder requires a new output directory. The normal test suite
replays both tree shapes and both query streams without timing, rebuilds
all result fingerprints and paired statistics from the samples, and
checks the source, input and result digests.

The [0.3 construction recorder](../construction/README.md#reproduction)
predates this test file. To select its original Go source list from this
tree, add `-overlay=benchmarks/latency/omit-latency.json` to that recorder's
`go test -c` command only. Compare the resulting worker with the
[`worker_sha256` pin](../construction/environment.txt) before use.
Run the regular tests and the lookup recorder without an overlay.
