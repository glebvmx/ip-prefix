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

## Further work

- Connect the sender and receiver theorems with a sufficient condition
  for acceptance under arbitrary delivery permutations, including option
  copying and ID assignment.
- Extend the forwarding contract to the exact bytes after hop mutation.
- Evaluate compressed lookup latency before considering a new index.
  A production alternative would also need a proof against reference LPM.

Live changes in consumers require a separate task for each project.
