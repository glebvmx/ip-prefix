# Native IPv6 fragmentation, one hop and reassembly

The [Rattler runner](../../bench_rt/relay/src/main.rt) times one process
on a pinned logical CPU. Each iteration splits a packet at IP MTU 1,280
with a new ID, forwards each fragment, reverses the order, marks the
final span CE, reassembles and checks every byte against the forwarded
whole packet with CE. The timer includes allocation and destruction.
Input generation, the whole-packet baseline and one warm-up per batch
are outside the timer. There is no route lookup, IPC or network I/O.
Allocation counts and peak memory were not measured in this experiment.

The IPv6 payload size includes all extensions and excludes the 40-byte
base header. Each input starts at Hop Limit 64 and ECT(0) and ends in
opaque protocol 253. Four headers mean Hop-by-Hop, Destination Options,
Routing and final Destination Options. The synthetic seven-header case
adds three more trailing Destination Options to exercise the walk limit.

Each size uses all six permutations of the three profiles. Each
[CSV row](samples.csv) records a timed batch of 2,000 small or 200 large
packets. Across 36 batches the runner processed 39,600 datagrams and
286,800 fragments. The table summarizes the six batch averages per
profile, in microseconds per datagram.

| Payload bytes | Extensions | Fragments | Min | Median | Max |
|---:|---:|---:|---:|---:|---:|
| 3,000 | 0 | 3 | 85.17 | 86.08 | 89.36 |
| 3,000 | 4 | 3 | 90.69 | 91.17 | 95.46 |
| 3,000 | 7 | 3 | 93.02 | 93.18 | 95.30 |
| 60,000 | 0 | 49 | 1,478.53 | 1,510.93 | 1,803.52 |
| 60,000 | 4 | 50 | 1,532.17 | 1,552.99 | 1,691.25 |
| 60,000 | 7 | 50 | 1,546.75 | 1,562.10 | 1,632.35 |

The four- and seven-header ranges overlap for 60,000 bytes. The
zero-header profile uses one fewer fragment at that size. The results
describe this shared host and do not establish latency bounds.

## Reproduce

Use the [pinned toolchain](../../ci/README.md) and a free CPU.
The [recorded environment](environment.txt) used CPU 10 on a Ryzen 9 5900X.
Write fresh samples to a separate file.

```bash
set -euo pipefail
ci/bazel //bench_rt/relay:relay
cmp bazel-bin/bench_rt/relay/relay{,.verdict}
sha256sum bazel-bin/bench_rt/relay/relay
nice -n 12 taskset -c 10 bazel-bin/bench_rt/relay/relay > relay-local.csv
```
