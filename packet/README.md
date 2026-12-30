# IP packet contracts

Use `@rattler_ip//packet:rattler_packet` for one complete datagram.
Pass link padding, transport framing and trailing packets separately.

`parse` borrows its input and checks the base header, declared length
and IPv4 option lengths. The IPv4 header includes any options. The
IPv6 base header is 40 bytes and the payload includes any extension
headers. A successful parse preserves the original bytes, even for a
received IPv4 packet with a bad checksum. Verify the IPv4 header with
`rattler_forward::checksum(packet.header()) == 0` or use `forward`,
which checks the header before modifying it.

`build(src, dst, hops, proto, options, payload)` constructs a fresh packet.
Use matching address families, including IPv6 for mapped addresses.
Include padding in the IPv4 options argument. It may occupy 0 to 40
bytes in multiples of four. For IPv6 pass empty options and put any
extension chain into the payload. The 16-bit size limit applies to the
whole IPv4 datagram or the IPv6 payload respectively.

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
2. `wire4_checksum` shows that checking the generated IPv4 header,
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
5. An extension step that returns a header consumes at least eight
   bytes, preserves the input as the header followed by the rest and
   takes the next protocol from byte zero. Fragment headers consume
   exactly eight bytes. A successful `walk` respects the supplied count
   bound. `forward` preserves length and leaves the input unchanged
   on error.

## Limits

The round trip covers packets built through this API. Reconstructing a
received packet with `build` can discard fields such as traffic class,
flow label or fragment metadata. Use `wire` or `emit_into` for exact
replay. Jumbograms and option-specific behavior are outside this model.
The [Go differential suite](../oracle/packets_test.go) tests extension
order, malformed chains, complete forwarded bytes and rejection cases.
The counter and checksum lemmas are described [separately](../forward/README.md).
See [the proof inventory](../PROOFS.md) for toolchain and machine assumptions.
