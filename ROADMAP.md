# Roadmap

| Stage | Delivery | Evidence |
|---|---|---|
| Dual-stack address and prefix library | [0.1.0](https://github.com/glebvmx/rattler-ip/releases/tag/v0.1.0) | [Reference search and exact cover](PROOFS.md) |
| IPv4 and IPv6 codecs | 0.2.0 | [Borrowed views and emit contracts](packet/src/lib.rt), [Go tests](oracle/packets_test.go) |
| IPv4 checksum, incremental changes, TTL and Hop Limit | 0.2.0 | [AnTT equivalence and expiry](forward/README.md) |
| IPv6 extensions | 0.2.0 | [Checked loop measures](packet/proofs/Invariants.antt), bounded traversal, malformed inputs |
| Fragmentation and reassembly | 0.2.0 | [Checked per-flow slot](fragments/README.md), [wire tests](oracle/fragment_test.go) |
| Immutable binary radix trie | 0.2.0 | [Equivalence proof](radix/README.md), [paired results](benchmarks/results/summary.csv) |
| Header construction | 0.3.0 | [Exact IPv4 and IPv6 encoding, checksum and parser round trip](packet/README.md) |
| Complete batch reassembly | 0.3.0 | [Every fragment, unique byte ownership and final header](datagram/README.md), [constant-time readiness](fragments/README.md) |
| First-fragment bounds | 0.3.0 | [UDP-Lite, SCTP and DCCP](docs/RFC.md), [send and receive tests](oracle/fragment_test.go) |
| Index construction and compression study | 0.3.0 | [240 measurements on 16 fixtures](benchmarks/construction/README.md). Retain the verified binary trie. |
| Acceptance in any arrival order | 0.4.0 | [Sender to receiver theorem and conditions](datagram/README.md#when-delivery-is-guaranteed), [delivery tests](oracle/delivery_test.go) |
| Exact forwarding bytes | 0.4.0 | [Hop mutation, checksum recomputation and rejection](packet/proofs/Forward.antt) |
| Packed lookup latency | 0.4.0 | [256 paired Go comparisons](benchmarks/latency/README.md). Keep the verified binary trie. |

## Further work

- Derive the frame admission predicates directly from the source
  packet and MTU. Extend acceptance to IPv6 extension chains and
  transport-specific first-fragment requirements.
- Connect forwarding of each fragment to forwarding the whole datagram,
  including a network marking some fragments CE.
- Measure an index that tests skipped bits before descending, across
  multiple route distributions. A production change would also require
  a proof of equivalence to reference LPM.

Live changes in consumers require a separate task for each project.
