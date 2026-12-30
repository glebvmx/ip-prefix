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
| Source admission | 0.5.0 | [Successful split and direct source profile](datagram/specs/Admission.antt), including IPv4 options and IPv6 first-header bounds |
| Extended IPv6 reception | 0.5.0 | [Exact bounded walk](packet/specs/Walk.antt), [variable Fragment offset](datagram/specs/Extended.antt) and [reordered delivery with CE](datagram/proofs/ChainWitness.antt) |
| One-hop delivery | 0.5.0 | [Forwarding and assembly commute under explicit conditions](datagram/specs/EndToEnd.antt), [Go comparison](oracle/relay_test.go) |
| Skipped-bit lookup | 0.5.0 | [32 tables across four distributions](benchmarks/guarded/README.md). Retain the verified binary trie. |
| IPv6 source through reassembly | 0.6.0 | [Every supported extension chain in any arrival order](datagram/specs/IPv6.antt), [exact byte example](datagram/proofs/SourceWitness.antt) |
| IPv6 hop with extensions | 0.6.0 | [Eligibility, expiry and CE](datagram/specs/ChainFlight.antt), [relay proof](datagram/specs/ChainRelay.antt), [native measurements](benchmarks/relay/README.md) |

## Further work

- Characterize successful source fragmentation from the original packet,
  ID and MTU, including exact first-header cutoffs.
- Evaluate guarded descent in native Rattler. Require equivalence to
  reference LPM and measured construction, lookup and memory costs
  before changing the production index.

Live changes in consumers require a separate task for each project.
