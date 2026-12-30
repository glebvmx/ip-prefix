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
Four [mutations](ci/negative) check IPv6 Hop Limit serialization, CE
propagation and refusal of valid input at two boundaries (a two-frame
batch and IPv4 TTL 2). Each must fail exactly its named generated goal.
An unrelated error, timeout or missing proof blocks acceptance. A hosted
Go check alone supplies no AnTT result.

## Packet and route proofs through 0.4

| Scope | Checked fact | Remaining test boundary |
|---|---|---|
| [Packet codec](packet/src/lib.rt) | On a successful parse, the borrowed wire value equals the input and header and payload lengths sum to its length. `emit_into` succeeds exactly for an equal-sized buffer, writes those bytes and preserves the buffer on rejection. These postconditions compose to give a lossless parse and emit round trip. | Arbitrary RFC grammars and semantic processing of individual option types are outside the parser contract. |
| [Builder](packet/README.md) | `Serialized` fixes every byte of IPv4 and IPv6. [Round](packet/proofs/Round.antt) proves the admissibility criterion, valid IPv4 checksum with options, parser acceptance and field recovery on typed inputs. | Upper-layer validation, jumbograms and transport checksums are outside the builder. |
| [Forwarding](packet/proofs/Forward.antt) | `Eligible` characterizes success. `changed` fixes every byte and all errors leave the packet untouched. `Recomputed` connects the IPv4 TTL update to full recomputation over the modified header, including options and both input zeros. | The [standalone word replacement](forward/README.md) requires a positive unchanged sum. Forwarding does not decide route or extension policy. |
| [Chain walk](packet/proofs/Invariants.antt) | Each extension consumes at least eight bytes. The two lengths partition the input size. Count stays within budget. Strict suffix measures prove termination of the walk and both option loops. `Walkable` suffices for success with a terminal and optionally one Fragment header. | Classification, order, malformed option handling and opaque terminals have differential coverage. |
| [Flow slots](fragments/README.md) | Checked bounds, progress and alignment of planned spans. Accepted bytes and previous marks are preserved. The [acceptance invariant](fragments/specs/Delivery.antt) tracks a partition in any order. Foreign keys cannot change the slot. Fixed deadline and cleanup contracts. A returned payload has no unoccupied positions. | Live identity uniqueness, resource policy and expiration scheduling belong to the caller. |
| [Readiness](fragments/specs/Count.antt) | The counter equals the population of the marks. For an active slot with known end, completion is equivalent to full coverage. | Runtime and space costs are observations. |
| [Source fragmentation](datagram/specs/Send.antt) | `Split` partitions the input. `Cuts` accounts for every emitted frame, its MTU bound, offsets, flags and exact serialization given the split. [Copied](datagram/specs/Options.antt) binds the original options to the retained TLVs and padding. The ID comes from the bounded caller argument. | Split point selection, option semantics and transport-specific minima have wire tests. |
| [Batch assembly](datagram/README.md) | `reassemble` is total. Every success satisfies `Assembled` over the original list. [Unique](datagram/proofs/Unique.antt) proves exactly one contribution at every payload position. The result includes the reconstructed header, length, CE handling and IPv4 checksum calculation. | Acceptance with mixed ECN values and longer chains is tested. |
| [Delivery](datagram/specs/Transit.antt) | From `fragment.split`, `Shape`, `Supported`, `Fits` and any permutation, `transit` establishes the exact premise of `reassemble.delivered`. The result is success with the sender body and finalized offset-zero header. [Witnesses](datagram/proofs/Witness.antt) instantiate the premises in both families. | [Raw byte conditions](datagram/README.md#when-delivery-is-guaranteed) remain hypotheses. IPv6 requires Fragment at byte 40 and an opaque terminal. The output can differ from the original datagram after IPv4 ID assignment. |
| [Radix](radix/README.md) | `equivalence` composes constructor, lookup and reference contracts. The result is the same optional pair for every table and query, including duplicates, host bits, misses and mapped inputs. Lookup is total. | No unconditional termination proof for construction or destruction. Space and runtime are measurements. |

The [external consumer](examples/src/main.rt) exercises both families from
construction through fragmentation, lookup, forwarding and reassembly.
Its byte-for-byte comparison is an executable test. The verifier checks
the Rattle source tree and binary pins before trusting cached outputs.
