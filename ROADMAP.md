# Roadmap

| Stage | Planned result | Acceptance criterion |
|---|---|---|
| Address library | Dual-stack prefixes, reference LPM and exact aggregation | Checked contracts, differential and fuzz tests, external consumer and paired measurements |
| Packet codecs | Borrowed IPv4 and IPv6 views, lengths, options, version checks and serialization | Parse and emit round trips for valid packets, explicit truncation errors, bounds proofs |
| Forwarding primitives | IPv4 checksum and incremental update, TTL and Hop Limit | Equivalence to full checksum computation, no underflow, defined expiry result |
| IPv6 extension headers | Bounded chain walker and per-header views | Progress and bounds proofs, unknown-header handling and malformed corpus |
| Fragmentation and reassembly | Explicit resource budgets, overlap policy, expiry and flow keys | No cross-flow mixing, conservation of accepted bytes and deterministic cleanup |
| Radix trie | Optimized immutable lookup for IPv4 and IPv6 | AnTT equivalence to the reference index including misses, duplicates and mapped inputs, identical million-entry benchmark datasets |

Before adopting a new backend, publish separate release measurements with
the same inputs and compiler profile. Live adapters and routing-policy
changes require reviews in the consuming projects.
