# IP packet contracts

Use `@rattler_ip//packet:rattler_packet` for one complete datagram.
Pass link padding, transport framing and trailing packets separately.

`parse` borrows its input and checks the base header, declared length
and IPv4 option lengths. The IPv4 header includes any options. The
IPv6 base header is 40 bytes and the payload includes any extension
headers. A successful parse preserves the original bytes, even for a
received IPv4 packet with a bad checksum. Verify the IPv4 header with
`rattler_forward::checksum(packet.header()) == 0` or use `forward`,
which checks the header before modifying it. `forward` checks framing,
then the hop counter and finally the IPv4 header checksum. TTL zero or
one therefore produces `Expired` even if the IPv4 checksum is bad.
With TTL at least two, a bad checksum produces `Checksum`. Both errors
preserve every input byte. Forwarding does not walk extension chains or
perform routing or policy checks.

Before sending any ICMP response, validate the original packet. For
IPv4, check the full header including options. Silently discard a bad
checksum even on `Expired`. Apply the
[ICMP error suppression rules](https://www.rfc-editor.org/rfc/rfc1812.html#section-4.3.2.7)
before sending Time Exceeded.

`build(src, dst, hops, proto, options, payload)` constructs a fresh packet.
Use matching address families, including IPv6 for mapped addresses.
Include padding in the IPv4 options argument. It may occupy 0 to 40
bytes in multiples of four. For IPv6 pass empty options and put any
extension chain into the payload. The 16-bit size limit applies to the
whole IPv4 datagram or the IPv6 payload respectively.

For IPv4, `build` supplies a template with ID and DF both zero.
Use `build_ipv4(src, dst, ttl, proto, id, df, options, payload)` to set
those fields explicitly. It takes two `Ipv4Addr` values, a 16-bit ID and
a Boolean DF flag. MF and Fragment Offset stay zero. The header checksum
includes the selected fields and all options.

Before transmitting, the sender must check the IP MTU and supply a
nonzero TTL. With DF clear, keep IDs unique for each source, destination
and protocol during the maximum datagram lifetime, even when the packet
fits the local MTU. The builder holds no ID allocation state.

## Machine-checked properties

The [Rattler contracts](src/lib.rt) are checked against the
[wire model](specs/Lib.antt). All functions in this module require total
execution in Rattler's model. The following proofs use the same fields
as the executable.

1. `build` returns an error only outside `Admissible`. Every successful
   output satisfies `Serialized`, which implies `Admissible` by
   [serialized_admissible](proofs/Round.antt). `wire4` and `wire6` fix
   every byte including the length fields, zero-initialized defaults,
   address order, counter, protocol, IPv4 options and payload.
2. For explicit ID and DF, `Serialized4` specifies the bytes and `readable4`
   proves parser admission. `wire4_fields_checksum` covers both DF values.
   Its specialization `wire4_checksum` shows that checking the template header,
   including the inserted checksum and options, yields zero. It uses
   the [Internet checksum model](../forward/specs/Lib.antt).
3. The [IPv4 option recognizer](specs/Options.antt) consumes one byte
   per step. The implementation skips entire option bodies. Its
   [invariants](proofs/Invariants.antt) and [proofs](proofs/Split.antt)
   show equivalence for end-of-list with zero padding, no-op and
   length-prefixed options. This checks the option envelope only.
4. [readable and round_trip](proofs/Round.antt) connect `build` to
   `parse`. Every serialized packet meets a framing condition that
   excludes parser errors. For addresses in their family widths the
   parsed source, destination, counter, protocol, options and payload
   equal the inputs to the builder. The partition contract gives exact
   header and payload concatenation. The accessor contracts expose
   those fields, and `emit_into` copies the original packet into an
   exactly sized buffer, leaving a mismatched buffer unchanged.
   For received packets, `view4` and `view6` recover header and payload
   slices, both addresses, the hop counter and protocol directly from
   the input bytes under the respective framing condition.
5. An extension step that returns a header consumes at least eight
   bytes, preserves the input as the header followed by the rest and
   takes the next protocol from byte zero. Fragment headers consume
   exactly eight bytes. A successful `walk` respects the supplied count
   bound. `Walkable` guarantees success for IPv6 with an opaque or
   upper-layer protocol, optionally preceded by a single Fragment
   header. With no extension, the protocol and payload are preserved
   and the count is zero. With a Fragment header the limit must allow
   one header. The result has count one, the header's Next Header byte
   and the exact payload after the eight-byte header. When M is set,
   the fragment data must be nonempty and a multiple of eight bytes long.
6. `forward` succeeds exactly for `Eligible` input. This requires a
   framed packet, a counter above one and, for IPv4, a valid header
   checksum. Framing errors are confined to `Version`, `Truncated`,
   `Length` and `OptionLength`. The `expired` and `checksum` contracts
   give exact conditions for the two other errors. Every failure
   preserves the complete input.
   On success `changed` specifies every output byte. IPv6 decrements
   Hop Limit at offset 7. IPv4 decrements TTL at offset 8 and updates
   the checksum at offsets 10 and 11. All remaining bytes are preserved.
7. The [forwarding proof](proofs/Forward.antt) establishes
   `Recomputed` on the [actual forwarding path](proofs/Lib.antt).
   Updating the checksum incrementally produces the same bytes as
   clearing the field and recomputing over the full updated IPv4
   header, including options. The resulting header verifies to zero.
   The proof starts with a received header that verifies to zero, so
   it covers both encodings of one's-complement zero at the input.

## IPv6 extension traversal

The [inductive relation `Walks`](specs/Walk.antt) describes supported
chains directly from the payload bytes. Start with the base header's
Next Header value, the complete payload, the caller's limit, a count of
zero and no Fragment header seen. The last four indices are the returned
protocol, exact remaining bytes, noninitial flag and total count.

* `done6` stops on a terminal protocol, including ESP and No Next Header.
* `follow6` consumes one `Link` with the encoded extent for Hop-by-Hop,
  Routing, Destination Options, AH or Fragment. It enforces the count
  limit, first position for Hop-by-Hop, unique Fragment header and
  nonempty eight-byte alignment of data when M is set. AH requires an
  even length field of at least two. For both options headers, a
  byte-at-a-time recognizer checks Pad1 and TLV lengths.
* `partial6` stops immediately after a noninitial Fragment header.
  Its Next Header value is reported without interpreting the remaining
  data as the start of another header.

The [loop invariant](proofs/Invariants.antt) preserves this relation in
both directions. The [proofs](proofs/Walk.antt) connect the executable
extension reader, TLV validator and walk to the model. On IPv6 input
every successful walk yields a derivation and every derivation rules
out error. `unique_walk` proves all derivations agree on the four
outputs. The simpler `Walkable` contract remains available to callers.

## Limits

The round trip covers packets built through this API. Reconstructing a
received packet with `build` can discard fields such as traffic class,
flow label or fragment metadata. Use `wire` or `emit_into` for exact
replay. Jumbograms and option-specific behavior are outside this model.
Traversal checks the structural rules above. It does not establish
option semantics, routing policy, AH authentication or transport validity.
The [Go differential suite](../oracle/packets_test.go) tests extension
order, malformed chains, complete forwarded bytes and rejection cases.
The counter and checksum lemmas are described [separately](../forward/README.md).
See [the proof inventory](../PROOFS.md) for toolchain and machine assumptions.
