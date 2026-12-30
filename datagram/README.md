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

For IPv4 or IPv6 with a terminal protocol right after the base header,
a successful `fragment` call and delivery of its frames exactly once
suffice. Any permutation works. [Admission.source](specs/Admission.antt)
derives the following facts from `fragment.split` and the source profile.

- [Shape](specs/Offsets.antt) bounds the IPv4 header and the padded
  copied options. On this IPv6 path the sender inserts Fragment at
  byte 40 and rewrites byte 6.
- [Supported](specs/Transit.antt) checks the [raw bytes](specs/Read.antt)
  of every emitted fragment. For IPv4 this includes lengths, checksum,
  option syntax, fragmentation flags and offset. For IPv6 it includes
  the non-atomic Fragment and the first upper-layer header. The sender's
  `firstUpper` proof uses [prefix preservation](specs/Upper.antt) for
  TCP, UDP, ICMPv6, UDP-Lite, SCTP and DCCP. Other terminal protocols
  have a zero minimum in this library.
- [Fits](specs/Delivery.antt) bounds the final length after restoring
  the offset-zero header. Eight-byte alignment bounds the number of
  frames by 8,192.

[Flow](specs/Flow.antt) recovers both addresses, protocol, assigned ID
and the byte containing ECN. [Offsets](specs/Offsets.antt) recovers the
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

## Test boundary

For arbitrary IPv6 extension chains we still require the received-byte
conditions. Deriving them from a successful split and forwarding across
all such chains remains open. No theorem guarantees a split for every
source and MTU, network delivery, ID uniqueness or transport semantics.

[Delivery tests](../oracle/delivery_test.go) check 1,680 permutations
and 59,520 incomplete, duplicate or substituted batches. The [hop
matrix](../oracle/relay_test.go) compares the compiled sender, forwarder
and receiver with independent Go bytes. Nine fixtures cover five hop
counts and four ECN values. In each of the 180 cases the driver
reassembles the untouched sender output and forwards the restored
datagram as a baseline, including expiry. All 24 orders of four frames are exercised
on live paths, including every CE subset for both ECT codepoints.
For the forwarded fragments the matrix covers 22,032 successful assemblies, 27,216 inconsistent ECN
rejections and 12 short-first-header rejections at the receiver.
[Other tests](../oracle/fragment_test.go) cover maximum batches,
conflicting keys and [upper-layer bounds](../docs/RFC.md).
