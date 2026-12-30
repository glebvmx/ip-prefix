# rattler-ip

[Русский](README.ru.md) · [Integration](docs/INTEGRATION.md) · [Design](DESIGN.md) · [Proofs](PROOFS.md) · [RFC coverage](docs/RFC.md)

A deterministic IPv4 and IPv6 library for [Rattler](https://github.com/glebvmx/rattler).
Use one address type and one prefix implementation for BGP, ARP, ACLs,
HOP NOS interfaces and HOP NOS Core policies. The library has no Go
runtime dependency. Go supplies an independent reference and measurements.

## Using the library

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

With Go 1.27.5 run `ci/public`. For Rattler, the independent Go differential
suite and fuzzing, follow [stand verification](ci/README.md).

At one million uniformly distributed host routes, median linear lookup took
110.11 ms for IPv4 and 138.43 ms for IPv6 with Rattler's baseline backend.
The corresponding Go medians were 2.85 and 4.08 ms. Both scans allocated
zero heap objects. Table strides were 18 and 32 bytes respectively.
This reference implementation prioritizes verifiable behavior. See the
[method](benchmarks/README.md), [all results](benchmarks/results/summary.csv)
and [roadmap](ROADMAP.md), including the planned radix trie.

[Apache License 2.0](LICENSE) · [Notices](NOTICE)
