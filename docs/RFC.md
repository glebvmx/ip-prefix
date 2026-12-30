# RFC coverage in 0.4.0

Coverage includes address, prefix and packet operations. Each row states what
can be checked today. [Proof inventory](../PROOFS.md) · [Test cases](../oracle/differential_test.go)

| Reference | Library behavior | Evidence and limits |
|---|---|---|
| [RFC 791 §3.1 and Appendix B](https://www.rfc-editor.org/rfc/rfc791.html#section-3.1) | Four octets, most significant first | Binary contracts and octet round trips. Base header and option lengths are tested separately. |
| [RFC 4291 §§2.2–2.3](https://www.rfc-editor.org/rfc/rfc4291.html#section-2.2) | IPv6 long, compressed and embedded dotted forms. All 129 bit counts. | Rattler grammar and parsing contracts, canonical address round trip, tests against Go. Suffix syntax has differential tests. |
| [RFC 4291 §2.5.5.2](https://www.rfc-editor.org/rfc/rfc4291.html#section-2.5.5.2) | Mapped range `::ffff:0:0/96` is IPv6. Explicit `unmap` extracts IPv4. | Family checks in the membership model and mixed-family tests. No implicit conversion of the deprecated compatible form. |
| [RFC 4632 §§3.1, 5.1](https://www.rfc-editor.org/rfc/rfc4632.html#section-3.1) | IPv4 prefix lengths 0 through 32, contiguous network masks, longest match, lossless cover | CIDR, LPM and union theorems. Route export and discard policy belong to the caller. |
| [RFC 5952 §§4–5, 7](https://www.rfc-editor.org/rfc/rfc5952.html#section-4) | Lowercase, no leading zero digits, leftmost longest zero run of at least two, dotted mapped tail | Standard formatter contract, idempotence proof, 256 zero-group layouts and mapped test cases. |
| [RFC 8200 §3](https://www.rfc-editor.org/rfc/rfc8200.html#section-3) | 16-byte IPv6 source or destination value | Binary round trip. See packet-specific coverage below. |

## Explicit API choices

IPv4 text uses four decimal octets with no extra leading zeroes. A prefix
has exactly one slash and a decimal count without sign or padding. There is
no zone, port, DNS name, whitespace trimming or URI syntax. Parsing keeps
the host part of an interface address. Network operations ignore it.
A mapped IPv6 address may match `::/0` and never matches `0.0.0.0/0`.
The inclusive final address is available for both families. IPv6 has no
broadcast operation in this API.

## Packet coverage

| Reference | Implemented behavior | Boundary |
|---|---|---|
| [RFC 791 §3.1](https://www.rfc-editor.org/rfc/rfc791.html#section-3.1) | Version, IHL, total length, options and padding, TTL, network byte order | No execution of source-route or timestamp options. The caller removes link padding. |
| [RFC 1071 §1](https://www.rfc-editor.org/rfc/rfc1071.html#section-1), [RFC 1624 §3](https://www.rfc-editor.org/rfc/rfc1624.html#section-3) | End-around carry, odd byte padding, incremental replacement including the dual zero case | See [checksum assumptions](../forward/README.md). No transport pseudoheader API. |
| [RFC 791 §§2.3, 3.2](https://www.rfc-editor.org/rfc/rfc791.html#section-3.2) | Source fragmentation honors DF, copies flagged options, aligns spans and recomputes checksums | Rejects refragmentation and overlapping ranges. IDs are supplied by the caller. |
| [RFC 8200 §§3–4](https://www.rfc-editor.org/rfc/rfc8200.html#section-4) | IPv6 lengths, Hop Limit, Hop-by-Hop, Routing, Destination Options, Fragment and AH extents | ESP and unknown protocols terminate traversal. No jumbograms, routing actions, ICMP generation, authentication or option action policy. |
| [RFC 4302 §2](https://www.rfc-editor.org/rfc/rfc4302.html#section-2) | IPv6 AH extent and alignment | Opaque contents. No IPsec processing. |
| [RFC 8200 §4.5](https://www.rfc-editor.org/rfc/rfc8200.html#section-4.5), [RFC 6946](https://www.rfc-editor.org/rfc/rfc6946.html) | IPv6 source fragmentation, eight-byte offsets, overlap discard, isolation of atomic fragments | Fragmented packets with inconsistent Next Header values are rejected as different keys. Atomic packets bypass the slot. Callers supply expiry and enforce link MTU. |
| [RFC 7112 §4](https://www.rfc-editor.org/rfc/rfc7112.html#section-4) | The first IPv6 fragment includes the supported extension chain and the known upper-layer header | The caller validates the upper-layer boundary for opaque protocols. |
| [RFC 3828 §3](https://www.rfc-editor.org/rfc/rfc3828.html#section-3), [RFC 9260 §3.1](https://www.rfc-editor.org/rfc/rfc9260.html#section-3.1), [RFC 4340 §5](https://www.rfc-editor.org/rfc/rfc4340.html#section-5) | Besides TCP, UDP and ICMPv6, both IPv6 paths enforce 8 bytes for UDP-Lite, 12 bytes for the SCTP common header, and the DCCP type, X bit and Data Offset bounds | No validation of SCTP chunks, transport checksums, DCCP option contents or endpoint state. |
| [RFC 3168 §5.3](https://www.rfc-editor.org/rfc/rfc3168.html#section-5.3) | Batch reassembly retains CE from any fragment and rejects a mixture of Not-ECT and ECN-capable fragments | Without CE, mixed ECT(0) and ECT(1) retain the codepoint at offset zero. The payload-only slot leaves header processing to its caller. |

The [forwarding proof](../packet/README.md) covers the complete
one-hop byte change. The [arrival order proof](../datagram/README.md#when-delivery-is-guaranteed)
assumes unchanged frames in a restricted wire profile. Transport-specific
first-fragment checks and multi-header IPv6 delivery have differential
tests. The packet modules provide building blocks. These rows do not certify a
complete forwarding implementation or a deployed router.
