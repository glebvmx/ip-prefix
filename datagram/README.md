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
slice. The model takes the chosen split point, preceding IPv6 link and
copied IPv4 options as parameters.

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

## Test boundary

The proofs characterize successful outputs and slot readiness.
They do not show that every valid wire batch is accepted, or that the
sender and receiver compose successfully for every MTU and permutation.
[Go tests](../oracle/fragment_test.go) compare both directions with
independently built packets. Cases include maximum batches, permutations,
gaps, duplicates, conflicting keys, nonzero ECN, extension chains and
[upper-layer bounds](../docs/RFC.md). Network delivery, transport
semantics and ID uniqueness remain outside this model.
