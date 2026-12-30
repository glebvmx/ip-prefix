# Differential test adapter

Build `//driver:driver` and set `RATTLER_IP_DRIVER` to the absolute path
of the resulting executable. Keep one process open across requests. The
adapter uses the public Rattler library directly. Its transport is tested
separately from the library's mathematical claims.

Each request or response starts with one byte followed by a four-byte
unsigned big-endian payload length, then exactly that many bytes. The first
byte is the operation for requests and the status for responses. Status
`0` carries a result. Status `1` has no payload and rejects invalid input
without consuming the next request. A frame larger than 32 MiB ends the
session after rejection. A truncated frame or I/O error exits with code 1.
Close stdin between frames to exit successfully.

An address consists of a family byte (`04` or `06` in hex) and four or
sixteen octets in network order. A prefix appends one unsigned byte for its
length in bits. A table concatenates zero or more prefixes. Text is UTF-8
without a terminator. Boolean results use one byte, `00` or `01`.

| Op | Request payload | Success payload |
|---|---|---|
| 1 | Address text | Address |
| 2 | Address | Canonical address text |
| 3 | CIDR text | Prefix preserving the address |
| 4 | Prefix | Canonical CIDR text preserving the address |
| 5 | Prefix | Masked prefix, last address, mask as an address |
| 6 | Prefix, address | Contains |
| 7 | Prefix A, prefix B | Overlap, A subnet of B, A supernet of B, intersection prefix if present |
| 8 | Table | Aggregated table |
| 9 | Address, table | Zero-based LPM index as big-endian uint32, or `ffffffff` for no match |
| 10 | Four or sixteen raw network-order octets | Address |

For example, operation 10 with `192.0.2.1` sends
`0a 00 00 00 04 c0 00 02 01` and receives `00 00 00 00 05 04 c0 00 02 01`.
