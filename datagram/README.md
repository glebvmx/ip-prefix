# Fragmentation and batch assembly

The [Rattler module](src/lib.rt) is total under the pinned Rattler model.
Use `fragment` at the source for a packet larger than the IP MTU.
Supply a fresh ID for the flow. Use `reassemble` for a bounded batch
of up to 8,192 fragments in any arrival order. Keep atomic IPv6 fragments
on their own receive path. The [streaming slot](../fragments/README.md)
is available for asynchronous arrivals with a caller-owned deadline.

## What the AnTT check establishes

**Sender.** [Cuts](specs/Send.antt) indexes the actual list of emitted
frames by the end of the last span. It starts at zero, advances by a
positive number of bytes and ends at the length of the fragmentable
body. The [loop proof](proofs/Send.antt) uses the contracts of
`next_piece`, `mark_fragment` and `finish`. Each frame fits its MTU.
The exact emitted bytes include the ID, offset, more flag and payload
slice. [Copied](specs/Options.antt) connects the original IPv4 option
bytes to the padded set carried by later fragments. It skips NOP, stops
at EOL and retains whole TLVs with the copy bit, in order. The ID comes
from the caller and must fit in 16 bits for IPv4 or 32 bits for IPv6.

**Decoder.** [Layout](specs/Wire.antt) relates a frame to its payload
and header. IPv4 uses the parsed IHL, checks the checksum and converts
offset units to bytes. For IPv6, `Chain` begins at byte six of the base
header and follows the Next Header field through each parsed extension.
`Reached` identifies the link to rewrite when removing the Fragment
header. The walk uses the [packet parser](../packet/README.md) and
its checked extension extents.

**Receiver.** [Assembled](specs/Batch.antt) relates the original list
of frames to the complete returned byte string. Its `Cover` witness
consumes one frame per step. Each step checks the flow, positive length,
alignment, vacancy, final extent and equality of every contributing
byte with its position in the final payload. The empty suffix requires
a known positive end, exact payload length and gapless marks.
[Unique](proofs/Unique.antt) counts covering intervals independently
of the slot's counter. For each payload index below the end the count
is exactly one.

The [loop invariant](proofs/Invariants.antt) reasons backwards from
a successful suffix. Every possible completed payload agrees with
already accepted bytes. The [step proof](proofs/Lib.antt) uses the
slot's preservation and storage guarantees to extend this agreement
to the preceding iteration. On return the borrowed payload supplies
the agreement witness. These proof objects do not allocate a second
list of frames at runtime.

The offset-zero fragment supplies the header. IPv4 clears the flags
and offset and recalculates IHL, total length and checksum with the
checksum field zeroed. IPv6 restores the preceding Next Header and
writes the new payload length. Both families propagate CE from any
fragment and reject a mix of Not-ECT and ECN-capable fragments.

## When delivery is guaranteed

For both families, a successful `fragment` call and delivery of all its
frames exactly once suffice. Any permutation works. For IPv6 with
extensions, see [the general proof](#longer-ipv6-chains) below.

For IPv4 and direct-terminal IPv6, [Admission.source](specs/Admission.antt)
derives the following facts from `fragment.split` and the source profile.

- [Shape](specs/Offsets.antt) bounds the IPv4 header and the padded
  copied options. On this IPv6 path the sender inserts Fragment at
  byte 40 and rewrites byte 6.
- [Supported](specs/Transit.antt) checks the [raw bytes](specs/Read.antt)
  of every emitted fragment. For IPv4 this includes lengths, checksum,
  option syntax, fragmentation flags and offset. For IPv6 it includes
  the non-atomic Fragment and the first upper-layer header. The sender's
  `firstUpper` proof uses [prefix preservation](specs/Upper.antt) for
  TCP, UDP, ICMPv6, UDP-Lite, SCTP, DCCP, encapsulated IP and ESP.
  Inner IPv4 requires the full IHL (20–60 bytes), inner IPv6 its 40-byte
  base header and ESP eight bytes for the SPI and sequence number.
  The caller checks the required extent of other opaque protocols.
  These rules apply at offset zero and do not recurse into a tunnel.
- [Fits](specs/Delivery.antt) bounds the final length after restoring
  the offset-zero header. Eight-byte alignment bounds the number of
  frames by 8,192.

[Flow](specs/Flow.antt) recovers both addresses, the IPv4 protocol,
the assigned ID and the byte containing ECN. [Offsets](specs/Offsets.antt) recovers the
exact span and payload. [Order](specs/Order.antt) transports the
partition through the permutation. [Transit](specs/Transit.antt)
combines these into `Deliverable`. The `delivery` lemma turns that into
`Arrivals`, the premise of the [executable contract](src/lib.rt).
`reassemble.delivered` then guarantees `Ok (arrived j)`. The `Live`
invariant tracks both outstanding spans and bytes already stored.
The [slot proof](../fragments/specs/Delivery.antt) guarantees each
insertion and the final end.

## One successful hop

[EndToEnd.source_relay](specs/EndToEnd.antt) compares two paths for
the same source profile. One restores the sender's datagram and forwards
it once. The other forwards each frame once, optionally marks any subset
of ECN-capable frames CE, permutes them and reassembles. Both reassemblies
succeed. Their final forwarded bytes agree after applying the combined
CE mark to the first path. The comparison starts with the assigned ID.
Replacing the original IPv4 ID also changes the checksum.

The theorem uses [packet forwarding](../packet/proofs/Forward.antt)
eligibility for the restored datagram and all fragments, the restored
family and the IPv4 recomputation guarantee. [Hop](specs/Hop.antt)
models the exact forwarding output followed by an external CE edit,
including a fresh IPv4 checksum. [ReadHop](specs/ReadHop.antt) proves
the frames remain readable. [Relay](specs/Relay.antt) transports
the key, coverage and marks through any permutation, then
[Whole](specs/Whole.antt) relates the header edits to forwarding the
entire restored datagram. [Witnesses](proofs/Witness.antt) instantiate
these contracts for both families, including CE arriving before the
unmarked offset-zero frame.

## Longer IPv6 chains

For any [Arrivals](specs/Delivery.antt) witness the same successful
receiver contract applies. Each fragment description must follow from
its wire bytes. [Extended](specs/Extended.antt) checks IPv6 framing,
a [Walks](../packet/specs/Walk.antt) derivation with budget eight,
the first Fragment location and preceding link, non-atomic flags and
the upper-layer extent on initial frames. The batch must have one key,
a compatible ECN class (all Not-ECT or all ECN-capable), a representable
restored length, exact body coverage and the header from offset zero.
The result propagates CE from any frame. `Relay.reorder` preserves these
conditions under any permutation. [ChainWitness](proofs/ChainWitness.antt)
checks the 73 output bytes for Hop-by-Hop, Routing, Fragment at byte 56,
Destination Options and UDP, in both orders with or without a CE mark.
The final fragment carries Next Header 253. The restored Routing header
uses 60 from the offset-zero fragment in both orders.

### From a successful split to those conditions

[IPv6.source](specs/IPv6.antt) starts with `fragment.split` and the
IPv6 family. It derives the receive conditions for every chain the
sender accepts. The following steps are proof terms.

1. [Survey](specs/Survey.antt) joins the seven-step validated walk
   with the sender's second traversal. Its trace updates the link
   and split after Hop-by-Hop or Routing. [Send](proofs/Send.antt)
   establishes that the first frame has room for the required bytes
   plus the eight-byte Fragment header.
2. [Sections](specs/Sections.antt) separates the repeated headers
   from the suffix. [Replay](specs/Replay.antt) transports a valid
   walk across equal header bytes. [Join](specs/Join.antt) and
   [Splice](specs/Splice.antt) account for the changed link, the
   extra step and the shorter body. Noninitial walks stop at Fragment.
   The initial walk reaches the terminal with enough upper-layer bytes.
3. [ChainFrame](specs/ChainFrame.antt) verifies each serialized frame.
   [ChainBatch](specs/ChainBatch.antt) recovers the key, spans, payload
   and original header. `IPv6.receive` gives `Arrivals` and exact input
   bytes in any order, including when the original already carries CE.
4. With source Hop Limit above one, [ChainFlight](specs/ChainFlight.antt)
   derives eligibility for each frame. An external rule selects frames
   by original bytes and cannot mark Not-ECT. [ChainRelay](specs/ChainRelay.antt)
   preserves the receive conditions. `IPv6.forward` proves that the result
   equals one hop on the input with CE if any arrival carries it. At
   Hop Limit zero or one, `IPv6.expire` establishes expiry of every frame.

[SourceWitness](proofs/SourceWitness.antt) instantiates the split for
81 bytes with Hop-by-Hop, Routing, Destination Options and UDP. At MTU
80 the two frames are 80 and 73 bytes long. Fragment starts at byte 56.
The final span receives CE and arrives first. The proof fixes the final
bytes including Hop Limit 63. [TestDriverIPv6SourceWitness](../oracle/relay_test.go)
checks that the executable emits those frames and rejects MTU 79.

## Test boundary

The theorems start from a successful split. An exact success criterion
on the original input, ID and MTU remains open. Network delivery, ID
uniqueness and transport semantics are caller responsibilities.

[Delivery tests](../oracle/delivery_test.go) check 1,680 permutations
and 59,520 incomplete, duplicate or substituted batches. The [hop
matrix](../oracle/relay_test.go) compares the compiled sender, forwarder
and receiver with independent Go bytes. Seventeen fixtures cover five
hop counts and four ECN values. Of the 340 cases, 136 expire. Live
cases exercise all 24 orders of four frames and every CE subset for
both ECT codepoints. This gives 41,616 successful assemblies of
forwarded fragments and 51,408 inconsistent ECN rejections. Separate
checks reject 60 altered keys or offsets and 28 batches with truncated
first headers. They accept 15 changes to noninitial Fragment Next Header
in two orders each. [Chain budget tests](../oracle/relay_test.go) exercise the walk limits.
[Other tests](../oracle/fragment_test.go) cover maximum batches and
[upper-layer bounds](../docs/RFC.md).
