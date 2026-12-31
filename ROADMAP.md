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

## RFC audit follow-up

This review covers [rattler-ip 0.6.0](https://github.com/glebvmx/rattler-ip/tree/611a1ca292c5351f62732418ceba5be52feb767c)
and the [network-specs snapshot](https://github.com/glebvmx/network-specs/tree/f6e99fe8e9e08a558b3f3fe3c9501f1ebd4ba1d2).
The [coverage matrix](docs/RFC.md) describes the current source tree.
The following acceptance criteria track the gaps found in that version.

### Packet handling

F1 and F2 passed [public CI](https://github.com/glebvmx/rattler-ip/actions/runs/53012576507)
and [stand verification at 7ed5a97](https://github.com/glebvmx/rattler-ip/commit/7ed5a9707ccafa0923525ff1e1f18b70c5501c79).
The run checked all [31 artifact digests](ci/stand/proofs.sha256),
both arrival orders, the [relay matrix](oracle/relay_test.go) and ten
negative controls. Three fuzzers completed 1,338,723 executions.

- [x] **F1 · P1 · IPv6 reassembly.** Match source, destination and ID.
  Restore Next Header from offset zero. Accept different values on later
  fragments in both arrival orders, including after a routing header.
  Discard an incomplete slot on overlap even when Next Header differs.
  Keep IPv4 Protocol in the IPv4 key. See
  [RFC 8200 §4.5](https://www.rfc-editor.org/rfc/rfc8200.html#section-4.5).
- [x] **F2 · P1 · DCCP-Listen.** Recognize type 10 with X set and Data
  Offset of at least five words. Check both endpoints at, below and above
  the first-fragment cutoff. Reject short headers and X clear. See
  [RFC 5596 §2.2.1](https://www.rfc-editor.org/rfc/rfc5596.html#section-2.2.1).
- [x] **F3 · P1 for direct transmission · IPv4 ID.** Keep the existing
  builder for templates. Allow explicit ID and DF for packets that fit
  the MTU. Check the checksum for both flag values and two successive IDs.
  Document the sender's responsibility for ID uniqueness and nonzero TTL.
  See [RFC 6864 §4.3](https://www.rfc-editor.org/rfc/rfc6864.html#section-4.3).

F3 passed [public CI](https://github.com/glebvmx/rattler-ip/actions/runs/53016660756)
and [stand verification at 6093b00](https://github.com/glebvmx/rattler-ip/commit/6093b007e3f95562d89fa891fd38215d22a3ad9f).
The [IPv4 builder tests](oracle/packets_test.go) checked both DF values,
including ID 0x12ff followed by 0x1300 at an IP MTU of 1,500 bytes.
All 31 artifact digests matched. The three fuzzers completed 1,629,242 executions.

### Receiver and sender boundaries

F4 passed [public CI](https://github.com/glebvmx/rattler-ip/actions/runs/53021316817)
and [stand verification at 3694b37](https://github.com/glebvmx/rattler-ip/commit/3694b370f6d3b1acebd42e78bfa59163c3ef962c).
At MTU 1,280 the [tunnel tests](oracle/fragment_test.go) rejected 24 and
32 bytes of space for the inner IPv6 header and accepted 40 and 48.
Both arrival orders passed. All 31 artifact digests matched and all ten
negative controls were rejected. Three fuzzers completed 1,321,857 executions.

- [x] **F4 · P2 · First fragment.** Account for the inner IPv4 IHL,
  40-byte IPv6 header and fixed ESP header prefix. Exercise the 1280-byte
  MTU case where Destination Options leave just 24 bytes for inner IPv6.
  Check sender and receiver, including reversed arrivals. Keep the caller
  contract explicit for other opaque protocols.
- [x] **F5 · P2 · Forwarding errors.** Document validation before any
  ICMP response. Check TTL 0, 1 and 2 with good and bad IPv4 checksums,
  observing the error variant and unchanged bytes on failure.

F5 passed [public CI](https://github.com/glebvmx/rattler-ip/actions/runs/53024400599)
and [stand verification at cd1c792](https://github.com/glebvmx/rattler-ip/commit/cd1c792170ac85daef87c34ca0d06791669c65af).
The [forwarding tests](oracle/packets_test.go) confirmed expiry at TTL 0
and 1 with either checksum. At TTL 2 only a valid header advanced the
packet. All five errors preserved every byte. All 31 digests matched
and three fuzzers completed 1,395,968 executions.

- [x] **F6 · P2 · IPv4 duplicates.** Document the strict overlap policy
  separately for each family. Test identical duplicates and partial
  overlaps independently, including cleanup of the streaming slot.
  Keep ambiguous overlaps rejected.

F6 passed [public CI](https://github.com/glebvmx/rattler-ip/actions/runs/53027665881)
and [stand verification at 501b881](https://github.com/glebvmx/rattler-ip/commit/501b881ea2375c8bf4d8c8446a818fde3784844b).
The [batch tests](oracle/fragment_test.go) rejected exact duplicates and
gap-free partial overlaps in both families. The [streaming checks](fragments/check/src/main.rt)
confirmed that an overlap closes an incomplete slot and leaves no payload.
All 31 digests matched and three fuzzers completed 1,468,012 executions.

- [ ] **F7 · P2 · Proof and test gaps.** Check exact mapped and unmapped
  addresses against Go. Specify the bytes of mask and last, CIDR text
  boundaries and the conditions for successful source fragmentation
  from packet, ID and MTU. Test both sides of each cutoff.
- [x] **F8 · P3 · References.** Link the first-fragment rule and its
  terminology, the corrected offset definition, DCCP-Listen and IPv4 ID
  requirements in the [matrix](docs/RFC.md#packet-coverage).

For behavior changes, update the Rattler contracts, AnTT model and
independent Go expectations together. Run the [stand checks](ci/README.md)
on the reviewed revision. Exercise source fragmentation, one forwarding
hop and reassembly with reordered frames and CE marks. Keep rejection
cases for foreign addresses, IDs, holes, overlaps and truncated headers.
Record the commit and check results before marking a behavior item done.

## Further work

- Test the [Rattler NOS adapter](docs/INTEGRATION.md#planned-integration-with-rattler-nos)
  with IPv4 and IPv6 interface addresses. Compare connected routes and
  longest-prefix matches against Go, including rejected policy inputs.

- Evaluate guarded descent in native Rattler. Require equivalence to
  reference LPM and measured construction, lookup and memory costs
  before changing the production index.

Live changes in consumers require a separate task for each project.
