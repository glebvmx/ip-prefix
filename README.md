<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/qedran-dark.svg">
  <img src="assets/qedran-light.svg" width="360" alt="QEDRAN — Quod Erat Demonstrandum.">
</picture>

# IP Prefix

[Qedran](https://github.com/glebvmx/rattler) · **Designed for AI. Verified by mathematics.**

AnTT results apply only to the stated properties and assumptions. Full compiler correctness remains open.

[Integration](docs/INTEGRATION.md) · [Design](DESIGN.md) · [Proofs](PROOFS.md) · [RFC coverage](docs/RFC.md)

A deterministic IPv4 and IPv6 library for [Qedran](https://github.com/glebvmx/rattler).
BGP, ARP and ACLs can share one address type and prefix implementation.
Qedran NOS is the planned consumer for interface addresses and routing
policies. The library has no Go
runtime dependency. Go supplies an independent reference and measurements.

## Using the library

The GitHub repository name is moving to `ip-prefix`. Existing consumers
keep the Bazel module `rattler_ip`, the Go module path in [go.mod](go.mod)
and their pinned archive names, versions and checksums.

Add `@rattler_ip//:rattler_ip` and `@rattle//library/std` to your target
following the [module setup](docs/INTEGRATION.md#add-the-bazel-dependency).
This lookup keeps the original row index so the caller can retrieve its
own route attributes.

```rust
use rattler_ip::{lpm, parse_addr, parse_prefix};

fn route() -> Option<usize> {
    let routes = [parse_prefix("::/0")?, parse_prefix("2001:db8::/32")?];
    let (index, _) = lpm(&routes, parse_addr("2001:db8::17")?)?;
    Some(index) // Some(1)
}
```

See the [executable examples](examples/src/main.rt) for all five consumers.

| Operation | Behavior |
|---|---|
| `parse_addr`, `format_addr`, `from_octets` | Standard `IpAddr`, `Ipv4Addr`, `Ipv6Addr`. Use each family's `octets()` for network byte order. |
| `parse_prefix`, `Prefix::new`, `format_prefix` | Preserve host bits. Reject invalid lengths. Support IPv4 /0–32 and IPv6 /0–128. |
| `masked`, `mask`, `first`, `last` | Network prefix, contiguous mask and inclusive address range |
| `contains`, `overlaps`, `subnet_of`, `supernet_of`, `intersection` | Compare within one family. Equal networks count as subnets. Intersections are masked. |
| `aggregate` | In-place exact cover. Keep the first returned number of rows. Aggregate only rows with equivalent policy. |
| `lpm` | Linear search. First index wins equal-length ties. A miss returns `None`. |

`::ffff:192.0.2.17` is IPv6. It matches `::/0` and misses `0.0.0.0/0`.
Call `unmap` explicitly to change its family. Zones are outside the grammar.

## Verification and cost

AnTT checks address round trips, canonicalization, masking, membership,
overlap symmetry, subnet transitivity, preservation of the address union,
LPM correctness and safety obligations. Complete CIDR text syntax,
the emitted mask and final address, and aggregate minimality have tests.
Read the [scope and assumptions](PROOFS.md) and [artifact hashes](ci/stand/proofs.sha256).

With Go 1.27.5 run `ci/public`. For Qedran, the independent Go differential
suite and fuzzing, follow [stand verification](ci/README.md).

## Packets and indexed routes

AnTT checks [header construction and forwarding](packet/README.md).
A successful hop decrements TTL or Hop Limit and leaves all other bytes
intact except the IPv4 checksum. The incremental update matches a full
recalculation including options. Failure leaves the entire packet intact.

For every successful [batch assembly](datagram/README.md), each payload
byte comes from exactly one input fragment. The [delivery theorem](datagram/README.md#when-delivery-is-guaranteed)
derives admission from successful IPv4 and IPv6 fragmentation, including
all extension chains accepted by the IPv6 sender. Deliver every fragment
exactly once in any order. The [IPv6 proof](datagram/specs/IPv6.antt)
recovers the original bytes. With Hop Limit above one, forwarding each
fragment and combining any permitted CE marks gives the same bytes as
forwarding the whole datagram with the combined mark. At zero or one all
fragments expire.

The [packet paths](examples/src/main.rt) build IPv4 and IPv6 datagrams,
fragment at the source, look up each destination, forward one hop and
reassemble in reverse order. The result must equal a single unfragmented
hop with the same congestion signal. The API also supports borrowed parsing, exact serialization, header
checksums, expiry, bounded IPv6 extension walks and streaming flow slots.

In the [native IPv6 benchmark](benchmarks/relay/README.md) the median
time to fragment, forward, mark, reorder, reassemble and compare a
3,000-byte IP payload with four extension headers was 91.17 µs. A
60,000-byte payload with the same headers took 1.55 ms.

[Packet integration](docs/INTEGRATION.md#6-and-7-ipv4-and-ipv6-forwarding-examples)
· [Checksum](forward/README.md) · [Reassembly](fragments/README.md) · [Radix index](radix/README.md)

AnTT connects the immutable radix index to linear search including
misses, ties and original prefix values. At one million uniform host routes
median lookup took 11.68 µs for IPv4 and 12.00 µs for IPv6 with the index.
Linear Rattler took 118.25 and 158.06 ms. No lookup heap allocations were
observed. Index construction is outside the timer. Median process peak RSS
rose from 23,148 to 78,316 KiB for IPv4 and from 39,676 to 90,092 KiB for IPv6.

A [separate construction study](benchmarks/construction/README.md)
on the same million-row fixtures measured 2.17–2.25 s for Rattler.
The experimental Go model projects a 2.57–2.59% space saving from node
packing. In [paired Go measurements](benchmarks/latency/README.md),
packing slowed lookup in 255 of 256 pairs. The library retains the
verified index. A [follow-up Go study](benchmarks/guarded/README.md)
tested the skipped bit before descending. At one million prefixes this
beat the plain model in 44 of 48 rounds. Results varied by distribution.

[Method and Go comparison](benchmarks/README.md) · [Results](benchmarks/results/summary.csv)
· [Roadmap](ROADMAP.md) · [Apache License 2.0](LICENSE) · [Notices](NOTICE)
