# Proof inventory

A checked contract connects a Rattler implementation to a mathematical
function. AnTT lemmas establish properties of that function for all
inputs satisfying their premises. The release check builds both parts
using the same pinned Rattler dependency.

## Machine-checked properties

| Claim | Scope and connection to code |
|---|---|
| Address text round trip and idempotence | [Address](proofs/Address.antt) uses the standard `IsIp`, `ip_text` and `ipv6_is_read` definitions. `parse_format` and `canonical_idempotent` consume exactly the successful-result contract of `parse_addr` and the rendering guaranteed by `format_addr`. The mathematical input must fit its family. |
| Binary address round trip | `binary_round4` and `binary_round6` compose standard `octets()` contracts with the four- and sixteen-byte clauses of `from_octets`. `octets_unique` covers the reverse direction with equal width and each byte below 256. All other slice lengths return `None`. |
| Prefix and membership | [Network](specs/Network.antt) models the family as a disjoint sum. [Laws](specs/Laws.antt) proves `mask_twice`, `mask_member` and the `membership` interval equivalence. The contracts of `masked`, `first`, `contains` and `cidr_contains` bind the executable to those definitions. |
| Relations | `overlap_symmetric`, `shared`, `covered`, `intersect_left` and `subnet_transitive` establish the containment laws. `intersection` implements the branch on those relations and returns a masked value or absence. |
| Exact aggregation | [Reduction](specs/Reduction.antt) constructs a reduction witness from masking, permutation, suppression and sibling merges. [Laws](specs/Laws.antt) supplies the required lemmas, including `siblings`. [Stack](specs/Stack.antt) describes the mutable slice. [Compact](proofs/Compact.antt) discharges actual generated goals for `insert`, `compact` and `aggregate`. The public postcondition quantifies over every address, with equal membership before and after taking the returned length. |
| Longest prefix match | [Search](specs/Search.antt) proves `search_correct`, `some_result` and `none_iff` by induction over the remaining table. A hit belongs to the input, matches, has maximal length and wins ties by lowest index. [Invariants](proofs/Invariants.antt) connects the traversal to `scan` at offset zero with no incumbent. |
| Arithmetic and memory safety | The [library](src/lib.rt) requires `never_panics`. The numeric kernel, binary decoding, insert, compaction, aggregation and lookup also require `total`. Rattler checks shift distances, overflow obligations and indexed accesses. Loop measures and the decreasing insert size establish termination under the model. |

[Verifier inputs](ci/stand/inputs.sha256) · [Proof and executable hashes](ci/stand/proofs.sha256) · [Toolchain pins](ci/stand/compiler.sha256)

## Tested properties and limits

- Parsing and formatting the complete CIDR string, including slash and
  length syntax, is tested against Go. The universal text round trip
  above concerns the address. The underlying standard parser has a
  partial, non-panicking contract. No general termination claim is made
  for text conversion or arbitrary I/O.
- The interval theorem describes the mathematical boundaries. Exact
  output bytes of `mask()` and `last()`, minimality and ordering of the
  aggregate, message framing and consumer policies are checked by tests.
  Allocation counts and timings are observations.
- The formal model is not a formalization of every paragraph of an RFC.
  See the [coverage matrix](docs/RFC.md). There is no
  live forwarding engine or deployment guarantee in this release.
- The [Rattler trust model](https://github.com/glebvmx/rattler/blob/625e6aad8840fc38b11b022cb30f152ca87b94c8/VERIFICATION.md)
  includes source-to-MIR translation, contract interpretation, the AnTT
  checker and native extensions, toolchain selection and cache integrity.
  Machine-code claims concern specific verdicts and the formal machine.
  Real Linux, hardware, resource exhaustion and scheduling remain
  assumptions. An instrumented benchmark copy has no verdict of its own.

## Recheck

Follow [the verification procedure](ci/README.md). The required run checks
library contracts, theorem and typing, executable verdict equality and
the absence of nonempty axiom reports. It includes a passing control, an
invalid IPv4 /33 membership postcondition and a false IPv6 /65 equality.
Six [mutations](ci/negative) check IPv6 Hop Limit serialization, CE
propagation and refusal of valid input at four boundaries (a two-frame
batch, IPv4 TTL 2, IPv6 Routing and a 12-byte SCTP common header). Two additional mutations
misplace the Fragment link after Routing and relax first-frame capacity
by eight bytes. Each failure must match its expected goal. For the
last pair CI also checks the failing handwritten proof and the prefix of the subgoal.
An unrelated error, timeout or missing proof blocks acceptance. A hosted
Go check alone supplies no AnTT result.

## Packet and route proofs through 0.6

| Scope | Checked fact | Remaining test boundary |
|---|---|---|
| [Packet codec](packet/src/lib.rt) | On a successful parse, the borrowed wire value equals the input and header and payload lengths sum to its length. `emit_into` succeeds exactly for an equal-sized buffer, writes those bytes and preserves the buffer on rejection. These postconditions compose to give a lossless parse and emit round trip. | Arbitrary RFC grammars and semantic processing of individual option types are outside the parser contract. |
| [Builder](packet/README.md) | `Serialized` fixes the template bytes. [Round](packet/proofs/Round.antt) proves template admissibility and field recovery. For explicit IPv4 ID and DF, `Serialized4` fixes all bytes, `readable4` proves framing and `wire4_fields_checksum` proves checksum validity including options. | Upper-layer validation, jumbograms and transport checksums are outside the builder. |
| [Forwarding](packet/proofs/Forward.antt) | `Eligible` characterizes success. `changed` fixes every byte and all errors leave the packet untouched. `Recomputed` connects the IPv4 TTL update to full recomputation over the modified header, including options and both input zeros. | The [standalone word replacement](forward/README.md) requires a positive unchanged sum. Forwarding does not decide route or extension policy. |
| [Chain walk](packet/proofs/Walk.antt) | [Walks](packet/specs/Walk.antt) is necessary and sufficient on IPv6. Protocol, remaining bytes, noninitial flag and count are unique. The relation checks encoded extents, TLV lengths, budget and structural order, stopping after a noninitial Fragment. | Option actions, routing semantics and authentication are caller concerns. |
| [Flow slots](fragments/README.md) | Checked bounds, progress and alignment of planned spans. Accepted bytes and previous marks are preserved. The [acceptance invariant](fragments/specs/Delivery.antt) tracks a partition in any order. Foreign keys cannot change the slot. Fixed deadline and cleanup contracts. A returned payload has no unoccupied positions. | Live identity uniqueness, resource policy and expiration scheduling belong to the caller. |
| [Readiness](fragments/specs/Count.antt) | The counter equals the population of the marks. For an active slot with known end, completion is equivalent to full coverage. | Runtime and space costs are observations. |
| [Source fragmentation](datagram/specs/Send.antt) | `Split` partitions the input. `Cuts` accounts for every emitted frame, its MTU bound, offsets, flags and exact serialization given the split. [Copied](datagram/specs/Options.antt) binds the original options to the retained TLVs and padding. The ID comes from the bounded caller argument. | An exact criterion for successful fragmentation from the packet, ID and MTU remains open. |
| [Batch assembly](datagram/README.md) | `reassemble` is total. Every success satisfies `Assembled` over the original list. [Unique](datagram/proofs/Unique.antt) proves exactly one contribution at every payload position. The result includes the reconstructed header, length, CE handling and IPv4 checksum calculation. | This success postcondition alone gives no acceptance guarantee. |
| [First header](datagram/specs/Upper.antt) | `upper_size` checks the extent for TCP, UDP, ICMPv6, UDP-Lite, SCTP, DCCP, inner IPv4 (IHL), inner IPv6 (40 bytes) and ESP (8 bytes). Any sufficiently long prefix preserves the required fields. `Split.route6` combines [the walk and selected link](datagram/specs/Survey.antt) with first-frame capacity for all supported IPv6 chains. | An opaque terminal has no modeled minimum. Transport checksums and message validity are outside the contract. |
| [Delivery](datagram/specs/Admission.antt) | `source` derives `Shape`, `Supported` and `Fits` from a successful split for IPv4 or a direct-terminal IPv6 source. [Transit](datagram/specs/Transit.antt) and [delivery](datagram/specs/Delivery.antt) yield `Arrivals` for any permutation. The receiver must return the exact restored datagram. | Every frame must arrive once. An assigned IPv4 ID can change the ID and checksum relative to the input. |
| [IPv6 source and delivery](datagram/specs/IPv6.antt) | `source` derives [readable frames](datagram/specs/ChainFrame.antt) from `Split` and the IPv6 family. `receive` supplies `Arrivals` and exact input bytes for every permutation via [ChainBatch](datagram/specs/ChainBatch.antt). Apply `reassemble.delivered` for success. | The sender walk allows seven extensions, the receiver eight including Fragment. Every emitted frame must arrive once. |
| [One-hop delivery](datagram/specs/EndToEnd.antt) | `source_relay` compares forwarding a restored datagram with restoring its forwarded fragments. Under the direct source profile and forwarding premises both assemblies succeed and final bytes agree after combining CE. [Examples](datagram/proofs/Witness.antt) cover each family. | Requires forwarding eligibility, restored family, IPv4 recomputation and only the modeled external CE edits. |
| [IPv6 forwarding with extensions](datagram/specs/IPv6.antt) | After successful source fragmentation, `forward` derives whole and per-frame eligibility from Hop Limit above one. Reassembling the forwarded frames in any order yields the once-forwarded input with combined CE. `expire` covers every frame at zero or one. | [External marking](datagram/specs/ChainFlight.antt) may select frames by original bytes. Not-ECT stays unchanged. Policy and delivery are external. |
| [Radix](radix/README.md) | `equivalence` composes constructor, lookup and reference contracts. The result is the same optional pair for every table and query, including duplicates, host bits, misses and mapped inputs. Lookup is total. | No unconditional termination proof for construction or destruction. Space and runtime are measurements. |

[SourceWitness](datagram/proofs/SourceWitness.antt) constructs an 81-byte
instance of the mathematical split. The [Go suite](oracle/relay_test.go)
checks the actual split and resulting bytes against that example.

The [external consumer](examples/src/main.rt) exercises both families from
construction through fragmentation, lookup, forwarding and reassembly.
Its byte-for-byte comparison is an executable test. The verifier checks
the Rattle source tree and binary pins before trusting cached outputs.
