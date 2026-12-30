# RFC coverage in 0.1.0

Coverage is specific to address and prefix operations. Each row states what
can be checked today. [Proof inventory](../PROOFS.md) · [Test cases](../oracle/differential_test.go)

| Reference | Library behavior | Evidence and limits |
|---|---|---|
| [RFC 791 §3.1 and Appendix B](https://www.rfc-editor.org/rfc/rfc791.html#section-3.1) | Four octets, most significant first | Binary contracts and octet round trips. Header layout and options are future work. |
| [RFC 4291 §§2.2–2.3](https://www.rfc-editor.org/rfc/rfc4291.html#section-2.2) | IPv6 long, compressed and embedded dotted forms. All 129 bit counts. | Rattler grammar and parsing contracts, canonical address round trip, tests against Go. Suffix syntax has differential tests. |
| [RFC 4291 §2.5.5.2](https://www.rfc-editor.org/rfc/rfc4291.html#section-2.5.5.2) | Mapped range `::ffff:0:0/96` is IPv6. Explicit `unmap` extracts IPv4. | Family checks in the membership model and mixed-family tests. No implicit conversion of the deprecated compatible form. |
| [RFC 4632 §§3.1, 5.1](https://www.rfc-editor.org/rfc/rfc4632.html#section-3.1) | IPv4 prefix lengths 0 through 32, contiguous network masks, longest match, lossless cover | CIDR, LPM and union theorems. Route export and discard policy belong to the caller. |
| [RFC 5952 §§4–5, 7](https://www.rfc-editor.org/rfc/rfc5952.html#section-4) | Lowercase, no leading zero digits, leftmost longest zero run of at least two, dotted mapped tail | Standard formatter contract, idempotence proof, 256 zero-group layouts and mapped test cases. |
| [RFC 8200 §3](https://www.rfc-editor.org/rfc/rfc8200.html#section-3) | 16-byte IPv6 source or destination value | Binary round trip. Packet processing, extension headers, hop limit and reassembly are outside this release. |

## Explicit API choices

IPv4 text uses four decimal octets with no extra leading zeroes. A prefix
has exactly one slash and a decimal count without sign or padding. There is
no zone, port, DNS name, whitespace trimming or URI syntax. Parsing keeps
the host part of an interface address. Network operations ignore it.
A mapped IPv6 address may match `::/0` and never matches `0.0.0.0/0`.
The inclusive final address is available for both families. IPv6 has no
broadcast operation in this API.
