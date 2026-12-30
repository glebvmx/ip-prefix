# Testing the skipped bit before descending

The [0.4 lookup study](../latency/README.md) showed how packing a unary
root can hide an early miss. This follow-up compares three **Go test
models** on prebuilt indexes. The public Rattler library keeps its
[verified binary tree](../../radix/README.md).

[Results](summary.csv) · [Inputs and work per pass](fixtures.csv) ·
[Timed batches](samples.csv) · [Environment](environment.txt) ·
[Source digests](recorder-inputs.sha256) · [Result digests](SHA256SUMS)

## Findings

At one million input prefixes the guarded model beat plain in 44 of 48
rounds and packed in 41. The table gives medians in ns per lookup and the
median change within each round. Negative means faster with the guard.

| Profile at 1M | Plain | Packed | Guarded | vs plain | vs packed |
|---|---:|---:|---:|---:|---:|
| IPv4 uniform | 376.8 | 554.7 | 311.1 | −17.7% | −41.8% |
| IPv4 nested | 360.7 | 561.1 | 355.3 | −2.1% | −37.7% |
| IPv4 balanced | 743.9 | 650.2 | 683.8 | −8.6% | +5.7% |
| IPv4 clustered | 384.2 | 543.8 | 369.2 | −6.4% | −32.5% |
| IPv6 uniform | 440.5 | 664.8 | 360.7 | −10.9% | −43.2% |
| IPv6 nested | 486.0 | 630.1 | 400.0 | −14.8% | −36.4% |
| IPv6 balanced | 915.3 | 811.0 | 750.4 | −13.9% | −7.0% |
| IPv6 clustered | 461.6 | 581.0 | 409.9 | −13.0% | −32.2% |

On the million-row IPv4 uniform table the guard cut the number of rows
inspected in a 256-query pass from 19,452 to 10,206. Clustering produced
a similar drop from 19,482 to 10,744 even though both halves of the tree
were populated. On balanced IPv4 it saved only 58 of 18,354 checks.
There the extra branch cost more than it saved in all six rounds.

Across all sizes, guarded won 123 of 192 rounds against plain and 159
against packed. Its median paired change was negative on 21 of 32 tables
against plain and 26 against packed. Individual timings varied widely.
Only ten tables showed a win over plain in every round. The runtime
reported zero allocations and zero GC cycles over 576 timed batches
(73,728,000 lookups). Validation used 8,192 query positions and 24,576
direct comparisons with the oracle before timing.

These measurements support keeping the production index unchanged.
The effect depends on where misses occur, and even favorable results
here do not establish a benefit in Rattler. A change to the library
would need its own equivalence proof and native measurements.

## How the check works

The [recorder](../guarded_test.go) builds three independent copies of
the [same bucket tree](../packing_test.go).

- **Plain** follows one bit per edge and tests every local candidate.
- **Packed** uses the existing bottom-up packing algorithm. It absorbs a
  single child if the combined bucket holds at most eight rows, retaining
  the deeper split position. Lookup tests every row in the merged bucket.
- **Guarded** uses the same packing algorithm. Before lookup, a simultaneous
  traversal of the original and packed trees records the missing edge and
  checks candidate identity and order. A branch requires at least four
  local rows. Skipping two consecutive edges in one bucket would take at
  least nine rows (4 + 4 + 1). The recorder rejects any such merge.

The guarded model stores the split in the low byte of the existing Go
depth field, the skipped bit's expected value in bit 8 and the number of
parent rows above it. A zero count means no check. If the query disagrees
at the skipped bit, lookup tests only the original parent rows and stops.
Those rows can match either side because the parent held them before
splitting. Otherwise lookup tests the whole bucket and follows the deeper
split. All models use full `netip.Prefix.Contains` checks and prefer the
earliest input row on equal lengths.

## Workloads

The matrix has 32 tables across IPv4 and IPv6, four profiles and four
sizes (1,000, 10,000, 100,000 and 1,000,000 input rows). Each query
stream contains 128 pairs. Repeated queries and duplicate routes are
possible. All data is synthetic.

| Profile | Routes | Probes |
|---|---|---|
| Uniform | Host routes, high bit always zero | Historical spread hits interleaved with high-bit misses |
| Nested | Same half of the address space, with a default, one prefix at each length and a mix of specific routes | Historical spread hits interleaved with default lookups |
| Balanced | Uniform host routes with the high bit alternating by input row | Hits paired with a flip of the second bit, both halves populated |
| Clustered | Same as balanced with the second bit equal to the first, creating two populated /2s | Identical row selection, second-bit flips fall into the two empty /2s |

The first two profiles reuse the [original generator](../inputs.go) and
the [0.4 spread sequence](../lookup_latency_test.go). Their query digests
and one-pass winner fingerprints must match the earlier measurements.
The last two take midpoint rows from 128 equal intervals of the input,
adjusting the low bit of each index to alternate halves. The linear
[Go oracle](../../oracle/oracle.go) determines actual misses and default
matches. The table hash covers network-order address bytes followed by
one prefix-length byte per row. The query hash covers concatenated
network-order addresses.

Before timing, every query's exact original index must agree with the
oracle in all three models. The guarded and plain models must inspect
the same number of candidates per query. Work counters are collected
outside the timer. The separate row test exercises both guarded edge
directions, both families together, defaults, ties, host bits and mapped
addresses. These checks establish experimental evidence. There is no
AnTT equivalence proof for either packing scheme.

## Measurement

After a GC and one warm-up batch per model, six rounds run every ordering
of the three models once. Each method runs twice in each position. One
batch repeats the full query stream 500 times, giving 128,000 lookups.
The timed loop includes a rolling fingerprint of the selected row indices,
checked afterwards against the repeated oracle sequence. Construction,
annotation, counter reads and result validation are outside the interval.
The Go runtime reports allocations, cumulative allocated bytes and GC
cycles around each batch. The study measures warm repeated queries on
one shared host. It gives no bound on cold-cache or tail latency, build
cost or production memory use.

The time columns report medians of six batch averages in ns per lookup.
Each percentage is the median over the six within-round changes
`100 × (guarded / comparison − 1)`. Negative means the guard was faster.
The summary also includes the minimum and maximum changes and the number
of rounds won against each comparator.

## Reproduction

Run from the repository root on Linux amd64 with Go 1.27.5 and a writable,
executable temporary directory. The recorded run used logical CPU 10.
The build tag keeps the new recorder out of older workers. Use the tag
for these measurements and their replay.

```bash
set -euo pipefail
sha256sum --strict -c benchmarks/guarded/recorder-inputs.sha256
work=$(mktemp -d)
export GOPROXY=off GOWORK=off GOTOOLCHAIN=local GOMAXPROCS=1
go test -c -buildvcs=false -trimpath -tags=guarded -o "$work/worker" ./benchmarks
grep -Fx "worker_sha256=$(sha256sum "$work/worker" | cut -d' ' -f1)" benchmarks/guarded/environment.txt
(cd benchmarks && nice -n 5 taskset -c 10 "$work/worker" \
    -test.run '^TestGuarded' -guard-out="$work/results")
(cd "$work/results" && sha256sum --strict -c SHA256SUMS)
go test -tags=guarded -count=1 -run '^TestGuarded' ./benchmarks
```

The recorder requires a new results directory. Normal tagged tests
reconstruct the inputs and all three trees, check the oracle answers and
recompute the work counts, fingerprints and summaries from the committed
observations without measuring again.
