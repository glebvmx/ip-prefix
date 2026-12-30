# Roadmap

| Stage | Delivery | Evidence |
|---|---|---|
| Dual-stack address and prefix library | [0.1.0](https://github.com/glebvmx/rattler-ip/releases/tag/v0.1.0) | [Reference search and exact cover](PROOFS.md) |
| IPv4 and IPv6 codecs | 0.2.0 | [Borrowed views and emit contracts](packet/src/lib.rt), [Go tests](oracle/packets_test.go) |
| IPv4 checksum, incremental changes, TTL and Hop Limit | 0.2.0 | [AnTT equivalence and expiry](forward/README.md) |
| IPv6 extensions | 0.2.0 | [Checked loop measures](packet/proofs/Invariants.antt), bounded traversal, malformed inputs |
| Fragmentation and reassembly | 0.2.0 | [Checked per-flow slot](fragments/README.md), [wire tests](oracle/fragment_test.go) |
| Immutable binary radix trie | 0.2.0 | [Equivalence proof](radix/README.md), [paired results](benchmarks/results/summary.csv) |

## Further work

- Prove field-by-field header construction and whole-batch reassembly.
- Extend transport-aware first-fragment checks beyond TCP, UDP and ICMPv6.
- Measure index construction cost and evaluate compressed nodes against
  the same reference and datasets.

Live changes in consumers require a separate task for each project.
