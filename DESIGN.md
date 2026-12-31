# Design

## Representation and ownership

[`std::net`](https://github.com/glebvmx/rattler/tree/625e6aad8840fc38b11b022cb30f152ca87b94c8/rattle/library/std/src/net)
provides `Ipv4Addr`, `Ipv6Addr`, `IpAddr`, standard text conversion and
network-order octets. The public library reexports the same types. There
is one implementation of each operation for the driver, examples and
benchmarks. Go is used independently for evaluation.

`Prefix::new(addr, bits)` validates an unsigned eight-bit prefix length against the
family width and returns an option. The stored address retains host bits.
A ghost field records the width invariant without occupying space in a
compiled row. All scalar arguments are immutable values. No operation
reads the network, a clock, process-global routing state or randomness.

## Address and prefix operations

For width W, bit count k and address n, define d = 2^(W − k).
The block number is floor(n / d). The network spans the inclusive
interval from block × d through (block + 1) × d − 1. The upper bound is
mathematical. The implementation avoids forming an out-of-range exclusive
end in a fixed-width register. It fills host bits by OR with an inverted
mask. Full-width shift cases take a separate branch. The mask discards
high bits by a defined fixed-width shift.

Membership compares family and block number. Prefix A is a subnet of B
if its bit count is at least B's and B contains A's address. This
includes equality. Two intersecting CIDRs have a containment direction,
so intersection returns the more specific masked prefix. A different
family gives false for all relations and no intersection.

`format_addr` and `format_prefix` return owned strings. Parsing and
formatting a prefix preserve host bits. For network keys, compare
`p.masked().addr()` and `p.bits()` using the original family.
`unmap` is explicit. For example, an IPv4 default route does not match
`::ffff:192.0.2.1`. Masking a mapped address at a length below 96 can
remove its mapped marker, while preserving its IPv6 family.

## In-place aggregation

1. Sort the caller's mutable slice by width, network address and bit
   count. A containing network precedes its children. Ties normalize
   to the same value.
2. Read each item before overwriting its slot. Mask it and compare
   against the last live entry. Discard covered items.
3. Two distinct equal-length entries in the same parent cover that
   parent. Pop one and retry with the masked parent. Each retry removes
   a stack item and one prefix bit. Otherwise append the item.
4. Return the number of live entries. The remaining suffix has no
   defined output meaning.

Sorting costs O(n log n) comparisons. The scan takes amortized O(n)
work. Its stack is inside the slice, with at most 128 nested merges.
The union proof works for every permutation of the original rows.
Ordering, minimality and reproducible output are checked against an
independent Go algorithm using merged intervals and a greedy aligned
cover. The algorithm cannot preserve arbitrary metadata, ACL precedence
or differing next hops. Partition by policy before aggregating.

## Reference search

`lpm(table, addr)` performs a single O(n) traversal with constant auxiliary
state. It returns the original entry and index to preserve the association
with route attributes. It updates on a strictly longer match. Duplicate
best matches keep the earliest index. No match returns `None`. The
[specification](specs/Search.antt) provides the target for the immutable radix trie.

## Evaluation

The [test driver](driver/README.md) is a separate checked executable.
Go sends framed data to a resident child for differential checks. The
[benchmark runner](benchmarks/README.md) performs native batches with no
IPC in the measured interval. Neither driver belongs to the library API.

## Packet processing

The [packet module](packet/src/lib.rt) borrows exactly one datagram. A
successful view retains raw bytes alongside header and payload slices.
`emit_into` copies every bit into an equally sized output. `build` creates
a fresh header from fields and computes the IPv4 header checksum. It
does not synthesize transport checksums. Padded frames must be delimited
before calling `parse`. IPv4 header checksum validation happens in
`forward` and the fragmentation adapters. Forwarding validates first
and applies the [one-word update](forward/README.md) to TTL and protocol.
IPv6 forwarding updates the base hop count. Extension semantics are a
separate call, so a router can select its own acceptance policy.

`extension` returns one borrowed header and its strictly shorter remainder.
`walk` bounds the number consumed, checks TLV extents in Hop-by-Hop and
Destination Options, and stops at noninitial fragments. The caller
decides how to handle opaque protocols and option action bits.

[Source fragmentation](datagram/src/lib.rt) computes the per-fragment
header size and asks [next_piece](fragments/README.md) for a span.
Later IPv4 fragments carry copied options with fresh padding. IPv6
repeats headers through Routing, or Hop-by-Hop alone if present without
Routing. The previous Next Header field points to Fragment. The split
keeps the complete extension chain and known upper-layer headers in
fragment zero. The first-fragment checks cover TCP, UDP, ICMPv6,
UDP-Lite, SCTP common headers, DCCP Data Offset, inner IPv4 headers
including options, the 40-byte inner IPv6 header and the eight-byte ESP
prefix. Callers enforce the boundary for other opaque protocols. Refragmentation
and atomic IPv6 fragments are excluded from reassembly.

A streaming caller selects a bounded flow slot and deadline. An accepted
range marks its bytes once. Overlap discards the matching slot. Key
mismatch leaves it unchanged. AnTT relates the counter to the number of occupied bytes.
The constant-time readiness test therefore replaces a second pass over
the occupancy map. The synchronous batch helper accepts up
to 8,192 fragments and builds the final header from offset zero. It
checks lengths again and recomputes the IPv4 checksum. This API owns no
global flow state, clock, eviction queue or network I/O.

The [delivery proof](datagram/specs/Admission.antt) constructs a plan from
the sender's header, body and ID. The plan is proof data. It requires
no new wire fields, reordering pass or runtime copy. The receiver first
decodes one frame to choose a key and capacity. It processes the entire
batch in arrival order, including that frame. This ties the streaming
slot's contracts to a byte-level specification of the final result.

The receiver also accepts [variable Fragment offsets](datagram/specs/Extended.antt)
under a description derived from the incoming bytes. The offset-zero
frame supplies the original header and link. The metadata records whether
any ECN-capable fragment carries CE. Mixing Not-ECT and ECN-capable
frames is an error. These checks use the same slot for both families.

[One-hop equivalence](datagram/specs/EndToEnd.antt) uses the restored
datagram as its baseline. This accounts for a fresh IPv4 ID. The
[network model](datagram/specs/Hop.antt) can mark any ECN-capable
fragment after forwarding and recompute its IPv4 checksum. The library
leaves this marking decision to the caller. For [IPv6](datagram/specs/IPv6.antt)
the sender records the walk and the position of its last repeated
header in the proof of a successful split. The receiver can replay
the repeated prefix for every fragment. On the first fragment it also
sees the suffix and the required upper-layer bytes. Inserting Fragment
uses one extra step of the eight-step receive budget. Forwarding changes
Hop Limit and a queue may change ECN. Both fields lie outside the chain
and leave its traversal intact. The source Hop Limit alone determines
whether every fragment advances or every fragment expires.

## Indexed lookup

The [immutable radix index](radix/README.md) stores original indices and
prefixes, branches on network-order bits, and keeps small buckets.
A traversal follows one path and compares its candidates with the same
first-index tie rule as the linear search. The extra table storage trades
memory and index construction time for repeated lookups. All consumers
can retain the reference search for small or short-lived tables.
A [paired Go study](benchmarks/latency/README.md) found that packing
unary nodes loses the early exit at a one-sided root on these fixtures.
The production index continues to inspect each branch bit.
[Testing the skipped bit](benchmarks/guarded/README.md) recovered some
early exits in Go. The payoff varied across route distributions.
