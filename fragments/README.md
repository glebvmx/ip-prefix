# Fragment payloads

Use `@rattler_ip//fragments:rattler_fragments` for byte ranges and a bounded
streaming slot. The [datagram adapter](../datagram/src/lib.rt) handles wire
headers. Validate the packet and extract its fragment fields before calling
this layer. Keep atomic IPv6 fragments out of the reassembly table.

## Splitting

Call `next_piece(total, offset, mtu, header)` with the fragmentable payload
length, the next byte offset, the IP MTU and the size of this fragment's
headers. Start at zero. Include the IPv6 Fragment header when present.
Recalculate the header size when IPv4 options differ between pieces.

Each successful call returns `Piece { offset, len, more }`. Send the slice
from `offset` through `offset + len` exclusive. Continue at that end if
`more` is true. Only the final piece may have a length that is not a
multiple of eight. The wire offset in units of eight is `offset / 8`.
The planner returns `None` for an empty remainder, invalid offsets, a total
above 65,535 or insufficient room. The caller decides whether a packet may
be fragmented, whether it needs fragmentation and which headers must fit
in the first piece.

## Reassembly

1. Use `FlowKey::new(src, dst, id, protocol)`. Addresses must have the same
   family. The IPv4 ID must fit in 16 bits. IPv4-mapped IPv6 remains IPv6.
   Protocol participates in the key only for IPv4. For IPv6, use the
   addresses and ID even when Fragment Next Header varies. Restore that
   field from the fragment at offset zero, regardless of arrival order.
   The caller owns ID reuse, isolation between interfaces or routing
   domains, and any source validation.
2. Allocate one `Reassembly::new(key, capacity, deadline)` per datagram.
   The payload budget is 1–65,515 bytes for IPv4 and 1–65,535 for IPv6.
   Account for IPv4 options and IPv6 headers before the Fragment header
   when enforcing the final IP size. Each slot allocates one byte array
   and one equally long occupancy array of booleans. Insertions allocate
   no further buffers. Bound the number of slots separately.
3. Call `slot.insert(key, offset, more, payload, now)`. Use byte offsets
   divisible by eight, non-empty payloads and one monotonic clock for
   `now` and the absolute deadline. Non-final pieces must leave room for
   a final piece. No arrival extends the deadline.
4. Use `slot.ready()` to check for completion and `slot.payload()` to
   borrow the assembled fragmentable bytes. Both use a constant-time
   count comparison. Consume the result before dropping the slot. Drive
   `slot.expire(now)` even when no datagrams arrive. The slot reads no
   clock and starts no timer. Expiry also releases a completed payload.
   Replace a closed slot with a freshly initialized one.

| Status | Effect |
|---|---|
| Pending | Accept the range and wait for more bytes |
| Complete | Accept the range and make the payload available |
| Foreign | Leave the slot unchanged, even if a foreign arrival is late |
| Invalid | Drop incomplete state for a malformed range or conflicting final extent |
| Overlap | Drop incomplete state on any overlap, including an exact duplicate |
| Expired | Release the slot when a matching fragment arrives at or beyond its deadline |
| Closed | Reject further matching inserts after discard, expiry or completion |

### Overlap policy

For IPv4, rejecting all overlaps is a local policy. The example in
[RFC 791 §3.2](https://www.rfc-editor.org/rfc/rfc791.html#section-3.2)
uses the most recent copy. Here even a byte-for-byte duplicate discards
the incomplete datagram, so network duplication can prevent delivery.

For IPv6, [RFC 8200 §4.5](https://www.rfc-editor.org/rfc/rfc8200.html#section-4.5)
requires abandoning overlapping fragments and permits a receiver to
ignore exact duplicates. This implementation treats duplicates as
overlaps too. Discard the datagram silently.

In both families, any shared payload byte in otherwise valid ranges
for the same incomplete datagram triggers `Overlap`, even if the bytes
agree. The slot releases storage and returns `Closed` on a later matching
insert. A completed slot already returns `Closed` and keeps its payload
until expiry or drop. The batch adapter rejects the entire batch if it
contains an overlap or an extra fragment after completion.

## Evidence

The [Rattler implementation](src/lib.rt) uses `#![total]`. The generated
contracts check arithmetic, indexing, progress and bounds of every
successful plan. The slot's ghost fields constrain buffer sizes, received
count, highest occupied end and declared final extent. The contract for
`insert` uses the [status model](src/lib.rt) with Pending and Complete
encoded as 0 and 1. A different key returns Foreign and preserves the
complete state. Success requires the original key and a time before the
fixed deadline. Invalid, Overlap and Expired close the slot with empty
storage. Explicit expiry is idempotent.

[Store.antt](specs/Store.antt) proves the update for each byte position.
An accepted interval was vacant. Its new marks are set and the values
equal the supplied bytes. Every marked position retains both its old mark
and its byte. `Covered` also proves the converse direction needed for
reassembly. Every marked byte after an accepted insert either was marked
before or lies inside the inserted interval. The public contract records
alignment, nonempty spans and the final extent. Only a final piece can
set that extent, which starts at zero.

[Count.antt](specs/Count.antt) defines `population` by counting the true
marks. Inserting into a vacant range increases the population by exactly
the length of the range. The slot invariants bind this count to the
executable counter and place every mark below the highest accepted end.
Once the final extent is known, it covers that high point. The `gapless`
theorem proves that the count equals this extent if and only if every
position before it is occupied.

[Marks.antt](proofs/Marks.antt) discharges the generated obligations for
initialization, overlap detection, storage and the readiness comparison.
For an active slot, `ready()` returns true and `payload()` returns a slice
exactly when the final extent is known and every byte up to it is marked.
An accepted insert returns Complete exactly when the resulting slot
satisfies that condition. The `contents` clause gives the exact slice.

### Acceptance in any order

[Model.antt](specs/Model.antt) defines a partition as valid `Piece` values
whose half-open ranges cover each payload byte exactly once. Each range
has positive length and an aligned start. Non-final ranges have aligned
lengths and stop before the total. A final range ends at the total.

[Delivery.antt](specs/Delivery.antt) proves `any_order` for every
`std.List.Permᴰ` derivation, including an arrival of the final range first.
Start with a fresh slot and a positive total within its capacity. For
each byte the mark plus the number of remaining ranges containing it
stays equal to one. This proves vacancy for the next range, enough unused
capacity and the absence of premature completion. The last byte's mark
determines whether the final extent is known. With no ranges left,
`Ready` holds and the final extent equals the original total.

The link to the executable is the recursive `Accept` contract.
`FlowKey::new` succeeds for `ValidKey`. For a valid family-specific
`Capacity`, `Reassembly::new` succeeds and establishes `Initial`.
For a nonempty suffix, `Accept` gives `Eligible` for its head. Use the same
key and a time before the fixed deadline on every call. The `accept`
clause then guarantees Pending or Complete. The `applied` clause preserves
the key, deadline, capacity and active state and gives the transition
needed by `Accept` for the suffix. At the empty suffix the `ready` and
`size` clauses of `payload()` guarantee a slice of the original length.
The span theorem concerns acceptance and length. The per-byte content
guarantees are in `stored`, `kept` and the [batch proof](../datagram/README.md).

[The executable checks](check/src/main.rt) cover edge lengths, malformed
ranges, gaps, arrival order, foreign keys, overlap and deadline transitions.
They include all six orders of three unequal pieces with exact and excess
capacity for each family, checking statuses and payload bytes.
These slot proofs assume a validated fragment description. Packet
decoding, resource exhaustion, the clock source and uniqueness of live
flow identities remain outside these claims.

With the [pinned environment](../ci/README.md) run

```sh
ci/bazel //fragments/check:fragment_check
bazel-bin/fragments/check/fragment_check
```
