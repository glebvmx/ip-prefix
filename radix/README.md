# Immutable radix index

Add `@rattler_ip//radix:rattler_radix` alongside
`@rattler_ip//:rattler_ip` and `@rattle//library/std`.

```rust
use rattler_ip::{IpAddr, Prefix};
use rattler_radix::Radix;

fn two_lookups(table: &[Prefix], a: IpAddr, b: IpAddr)
    -> (Option<(usize, Prefix)>, Option<(usize, Prefix)>)
{
    let routes = Radix::new(table);
    (routes.lookup(a), routes.lookup(b))
}
```

Build once per routing snapshot. The index owns its entries, so the input
slice may be released. Keep associated route attributes in original row
order. Rebuild the index when changing the snapshot. Lookup returns the
original row index and unmasked prefix. Ties retain the first input row.
An empty table or a miss returns `None`.

## Structure

Each node has two optional children. A child edge selects the next
network-order bit, starting with the most significant. An unsplit node
holds up to four initial rows, making small subtrees cheap. On splitting,
they stay in place. New longer prefixes descend through exactly one edge.
A prefix ending at this depth stays here. For such a prefix, a local
entry with an equal network and bit count prevents a duplicate append.

Both families share the tree. Local matching always checks the original
family, so a mapped IPv6 address retains IPv6 semantics. Only terminating
prefixes can join a bucket after splitting. For each family, every prefix
ending at a given node has the same network, yielding at most two extra
terminal rows alongside the four initial ones.

A query considers local candidates and follows one branch. A child can
supply only a prefix longer than the current depth. The local candidate
wins equal-length ties. At most 128 edges can be traversed. A lookup
needs no temporary heap collection. The depth and bucket bounds here are
algorithmic reasoning. Actual time and memory depend on the distribution,
insertion order and compiler profile.

## Formal connection

[The model](specs/Lib.antt) uses the address and prefix definitions and the
same `step` and `scan` as [reference LPM](../specs/Search.antt). The model
of an index gives its observable answer for each query and a structural
size used for termination.

- `same_side` derives the branch decision for matching queries from CIDR
  containment. `add_one` and `add_zero` show that updating one child has
  the same effect as appending the indexed row to the reference scan.
- `add_here` checks the split and unsplit cases separately. A short row
  inserted after a split cannot displace a matching, more specific child.
  `duplicate` proves that ignoring a repeated terminal entry preserves
  the result, including its original index.
- [Generated goals](proofs/Lib.antt) apply those lemmas to the actual
  mutable operations. The [constructor invariant](proofs/Invariants.antt)
  states that scanning the unread suffix from the current index answer
  gives the result of scanning the entire original table from scratch.
- `equivalence` composes the checked postconditions of `Radix::new`,
  `Radix::lookup` and `lpm` to prove equality of their optional results.
  The result includes the input index, family, original address and
  prefix length. No ordering, uniqueness or normalized-input precondition
  is required.

The library requires `never_panics`. Lookup additionally requires `total`
and decreases a structural measure across recursive calls. The construction
contract applies when it returns. Construction and destruction have no
general termination claim. Allocator success and sufficient runtime
resources remain assumptions as discussed in [PROOFS.md](../PROOFS.md).

## Choosing a representation

The [construction study](../benchmarks/construction/README.md) measures
the public constructor and compares the shape of this tree with a
benchmark-only model of packed unary nodes. The library uses the checked
binary representation described above.
