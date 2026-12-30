# Forwarding primitives

Depend on `@rattler_ip//forward:rattler_forward`. The three functions are
total and allocation free. They operate on caller-provided values and do
not select routes or send ICMP messages.

- `checksum(bytes)` takes big-endian words, padding an odd final byte
  with a low zero. Set the checksum field to zero before generating an
  IPv4 header checksum. To validate a received IPv4 header include its
  checksum field and expect zero. Pass only the header, including any
  options. See [RFC 1071 §1](https://www.rfc-editor.org/rfc/rfc1071.html#section-1).
- `decrement(hops)` returns `None` for 0 and 1. Otherwise it returns the
  remaining IPv4 TTL or IPv6 Hop Limit after one hop.
- `replace_word(check, old, new)` updates an IPv4 checksum for one aligned
  16-bit replacement using [RFC 1624 §3](https://www.rfc-editor.org/rfc/rfc1624.html#section-3).
  For TTL, combine the counter and protocol into one big-endian word.
  Keep the low byte unchanged. IPv6 has no corresponding header checksum.

## Evidence

[The executable](src/lib.rt) specifies the checksum in terms of an
unbounded sum over bytes with alternating weights 256 and 1. The
[loop invariant](proofs/Invariants.antt) equates folding the accumulator
and remaining input with folding the entire original sum. Each addition
returns an end-around carry in 16 bits.

The [AnTT specification](specs/Lib.antt) defines folding so that zero
stays zero and positive multiples of 65,535 become 65,535. Thus their
complemented checksum is zero. The `replacement` theorem relates the incremental update to a
full recomputation. The `replace_aligned` theorem applies this identity
to a byte string with any number of leading whole words and any suffix.
The original checksum must be the generated checksum for the original
data, with the checksum field cleared. At least one unchanged byte must
be nonzero. For an IPv4 TTL update the unchanged version nibble ensures
this. All-zero inputs fall outside this equivalence because one's
complement arithmetic has two encodings of zero.

`expires` and `forwarded` establish the counter policy. The compiler
also checks termination, arithmetic bounds and access safety. Header
layout, validation and selection of the word to update belong to the
packet layer.
