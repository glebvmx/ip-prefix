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

The [transit theorem](specs/Transit.antt) connects the postcondition
`fragment.split` to the precondition of `reassemble.delivered`. For a
successful split into frames `F`, the following are sufficient.

- [Shape](specs/Offsets.antt) requires a 20–60 byte IPv4 header and at
  most 40 copied option bytes, both word aligned. The IPv6 split is at
  byte 40 with the preceding link at byte 6.
- [Supported](specs/Transit.antt) requires each frame in sender order
  to satisfy [Readable](specs/Read.antt). This is a predicate on raw
  bytes. IPv4 requires framing, checksum, a nonzero fragment field and
  clear reserved and DF bits. IPv6 requires a non-atomic Fragment
  immediately after the base header and a terminal protocol without a
  transport-specific minimum. This excludes TCP, UDP, ICMPv6, DCCP,
  SCTP and UDP-Lite on the IPv6 path.
- [Fits](specs/Delivery.antt) requires a representable final length
  with the restored offset-zero header.
- The received list is any permutation (`Permᴰ`) of `F`. Every frame
  arrives once, unchanged.

[Flow](specs/Flow.antt) recovers both addresses, protocol, assigned ID
and the byte containing ECN. [Offsets](specs/Offsets.antt) recovers
the exact span and payload. [Order](specs/Order.antt) transports
the partition through the permutation. Eight-byte alignment and the
length bound imply at most 8,192 frames. The proof selects the first
**sent** frame as the source of the header, even when it arrives last.

The theorem produces a [Deliverable](specs/Delivery.antt) witness
without assuming successful parsing, insertion or completion. The
`Live` invariant tracks which bytes remain to arrive and which match
the sender body in the slot. The [slot proof](../fragments/specs/Delivery.antt)
guarantees each insertion and the final end. The executable
[reassemble contract](src/lib.rt) therefore yields `Ok (expected p)`
for every such order. This is the original body under the restored,
adjusted and finalized offset-zero header. A new IPv4 ID can change both
the ID and checksum relative to the original input.

[Concrete AnTT witnesses](proofs/Witness.antt) cover both receive orders
for two fragments in each family. They also instantiate `transit` with
an IPv4 ID change and three IPv6 fragments delivered with offset zero
last. These are explicit mathematical splits. The Go tests separately
exercise the compiled sender.

## Test boundary

We have no theorem that every successful split satisfies `Supported`
or that arbitrary extension chains and mixed ECN values are accepted.
The exact-output guarantee for **successful** assembly still applies to
those cases. [Delivery tests](../oracle/delivery_test.go) check four
wire fixtures, including Hop-by-Hop. They compare the sender with an
independent Go reference, then check 1,680 permutations and 59,520
incomplete, duplicate or substituted batches. [Other cases](../oracle/fragment_test.go)
include maximum batches, conflicting keys, nonzero ECN and
[upper-layer bounds](../docs/RFC.md). Network delivery, transport
semantics and ID uniqueness remain outside this model.
