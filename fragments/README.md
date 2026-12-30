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
   For IPv6 this API also requires the same Fragment Next Header on every
   insert. Treat conflicting values as invalid in a receiver. The caller
   owns ID reuse, isolation between interfaces or routing domains, and any
   source validation.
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
4. Use `slot.payload()` on completion. It checks every mark in the
   declared range before returning the borrowed fragmentable bytes.
   This final scan is linear in the payload size. Consume the result
   before dropping the slot. Drive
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
and its byte. [Marks.antt](proofs/Marks.antt) connects these facts to
the slice search and write obligations. The public postconditions expose
`Kept` and `Stored` and account for every added byte. The highest end
never decreases on success and fits within the final extent on completion.
The `no_gaps` postcondition of `payload()` proves that every position in
any returned slice is marked. Its `contents` clause gives the exact slice.

[The executable checks](check/src/main.rt) cover edge lengths, malformed
ranges, gaps, arrival order, foreign keys, overlap and deadline transitions.
The count test that signals Complete has test coverage. There is no
separate proof of the global cardinality invariant for this counter
or of a complete wire-level receiver. Resource
exhaustion and the caller's clock and flow identity remain outside these
claims.

With the [pinned environment](../ci/README.md) run

```sh
ci/bazel //fragments/check:fragment_check
bazel-bin/fragments/check/fragment_check
```
