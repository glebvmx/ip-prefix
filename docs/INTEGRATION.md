# Integrating IP Prefix

Use the [standalone consumer](../examples/src/main.rt) to check a dependency
upgrade. It exercises five integration patterns and two complete packet paths. These examples
describe how to call the library. Each project retains its own protocol
validation, routing policy and release process.

## Add the Bazel dependency

Use Bazel 9.3.1 and a compatible, pinned [Qedran toolchain](https://github.com/glebvmx/rattler).
Set `RATTLE_ROOT` to its `rattle` module directory containing `MODULE.bazel`
and `build/rattle`. The module name is `rattle` and the IP library module
name is `rattler_ip`.

Obtain the `rattler_ip-0.6.0.tar.gz` release asset and set
`RELEASE_SHA256` to its trusted 64-digit hexadecimal SHA-256. In the
directory containing the archive, verify the bytes and print a Bazel
integrity string.

```bash
set -euo pipefail
archive=rattler_ip-0.6.0.tar.gz
printf '%s  %s\n' "${RELEASE_SHA256:?}" "$archive" | sha256sum --strict -c -
printf 'sha256-%s\n' "$(openssl dgst -sha256 -binary "$archive" | openssl base64 -A)"
```

In the consuming project's root `MODULE.bazel`, add these entries once.
Replace the sample URL with the archive's absolute file URL and replace
the entire integrity value with the string printed above.

```starlark
bazel_dep(name = "rattle")
bazel_dep(name = "rattler_ip", version = "0.6.0")
archive_override(
    module_name = "rattler_ip",
    urls = ["file:///absolute/path/rattler_ip-0.6.0.tar.gz"],
    strip_prefix = "rattler_ip-0.6.0",
    integrity = "sha256-REPLACE_WITH_BASE64_DIGEST",
)
```

Copy the [example package](../examples) into a fresh consumer workspace
as `examples/`. Use the external label in its `BUILD.bazel`. Include
`@rattle//library/std` explicitly so the executable has the standard
prelude and allocator.

```starlark
load("@rattle//bazel:rules.bzl", "rattle_binary")

rattle_binary(
    name = "consumer",
    deps = [
        "@rattler_ip//:rattler_ip",
        "@rattler_ip//packet:rattler_packet",
        "@rattler_ip//datagram:rattler_datagram",
        "@rattler_ip//radix:rattler_radix",
        "@rattle//library/std",
    ],
)
```

Run `bazel run --override_module="rattle=$RATTLE_ROOT" //examples:consumer`.
Exit code 0 means all example cases passed. Codes 1 through 7 identify
the failing example in the order below. Keep proof checking enabled.
The examples are executable tests. For the scope of formal claims, see
[PROOFS.md](../PROOFS.md).

## 1. BGP destinations and route lookup

For ordinary unicast prefix NLRI, the BGP decoder supplies the address
family. Interpret the prefix length as a **bit** count, validate it against
32 or 128, then consume exactly `(bits + 7) / 8` octets using integer
division. A zero-length prefix consumes no address bytes. Reject truncated
input. Copy the significant octets into the start of a zeroed 4- or
16-byte address buffer and call `from_octets`, then
`Prefix::new(addr, bits)?.masked()`. Masking removes unused low bits of
the final octet. For example, a 25-bit IPv4 prefix with octets
`c0 00 02 ff` becomes `192.0.2.128/25`. When encoding, start with
`masked()` and emit only the required octets. The caller handles additional
NLRI fields, including any path identifier.

The [BGP policy draft](https://github.com/glebvmx/rattler-bgp/blob/478e934a4e6bceb9b0a3cd811efd23214e93099d/src/lib.rt) stores a family, four network-order 32-bit words and a bit count.
For IPv4 use the first word and require the remaining three to be zero.
For IPv6 concatenate all four from most to least significant. Check the
original count against the family width before narrowing it to a byte.
Require an already masked network for policy input. Keep family zero as
the separate wildcard used by the filter. For a non-wildcard filter, use
`route.subnet_of(filter)` together with the inclusive GE and LE bounds.

Keep route attributes in the same order as the input prefixes.
`lpm(&routes, destination)` returns the original zero-based index and
prefix. It selects the first of equally specific matches. BGP best-path
selection remains a separate decision.

Call `aggregate(&mut destinations)` on an independent buffer of prefixes
with equivalent forwarding and export policy. Read only the first
returned number of entries. Aggregation rearranges its input and preserves
the address union. It has no knowledge of next hops, path attributes,
withdrawals or ACL rule priority.

## 2. ARP over Ethernet and IPv4

In the [Ethernet and IPv4 design](https://github.com/glebvmx/rattler-arp/blob/c562bb010e6d7c6b118ad69a2d0c100cd6ca70ad/DESIGN.md), SPA and TPA start at offsets 14 and 24 in the 28-byte payload. A zero SPA can be parsed. The ARP learning policy decides whether to accept it.

Validate the frame and protocol address length in the ARP decoder before
passing each four-byte protocol address to `from_octets`. Require
`Some(IpAddr::V4(ip))`. The sender bytes `c0 00 02 11` correspond to
`192.0.2.17` and `ip.to_bits() == 0xc0000211`. Use `ip.octets()` to
write the address back in network order. Hardware addresses and ARP state
stay in the caller.

## 3. IPv4 ACL membership

`cidr_contains(address, network, bits)` accepts the same unsigned,
most-significant-octet-first representation. It compares the leading
bits, ignores host bits in `network` and returns false for lengths above
32. For example, `cidr_contains(0xc0000211, 0xc00002ff, 24)` succeeds.

Validate rule syntax and the complete rule list before evaluating any
packet. A malformed rule must reach the caller's validation error path.
A false membership result alone cannot distinguish an invalid length from
a valid miss. Preserve first-match ordering and any rule identifiers.

## 4. Interface addresses for Qedran NOS

Use `parse_prefix` like Go's `netip.ParsePrefix`. A parsed
`192.0.2.17/24` retains the interface address. Store it separately from
the connected network `192.0.2.0/24` returned by `masked()`. For exchange
with Go, validate the address, reject zones, and use `Addr.AsSlice()` to
preserve its four- or sixteen-byte representation. Carry the prefix length
separately.

The mapped address `::ffff:192.0.2.17` stays IPv6. IPv4 membership and
LPM exclude it unless the caller deliberately converts it with `unmap`.
Apply such a conversion only when that interface's policy requires it.

## 5. IPv4 policy input for Qedran NOS

The example’s `policy_prefix` adapter applies a stricter policy at the
input boundary. A bare IPv4 address becomes a host prefix. An explicit
CIDR must already have zero host bits. Check the original family before
any conversion. Reject unsupported entries before building the policy.

| Input | Result |
|---|---|
| `192.0.2.17` | `192.0.2.17/32` |
| `192.0.2.0/24` | `192.0.2.0/24` |
| `192.0.2.17/24` | Reject host bits |
| `192.0.2.17/33` | Reject invalid length |
| `2001:db8::/32` | Reject IPv6 |
| `::ffff:192.0.2.17`, `::ffff:192.0.2.0/120` | Reject mapped IPv6 |

Keep allow and exclusion sets separate. Check exclusions explicitly before
granting access. For example, a policy allowing `192.0.2.0/24` and excluding
`192.0.2.17/32` must still deny that host after any aggregation. Combining
the two sets with `aggregate` would erase the exception. The consumer
owns policy precedence, default decisions and installation.

## 6 and 7. IPv4 and IPv6 forwarding examples

The examples send 3,000 data bytes, split at MTU 1,280, select a route
for each fragment, forward once, reverse the fragment order and reassemble.
IPv6 starts with ECT(0), Hop-by-Hop, Destination Options, Routing and
final Destination Options. The sender inserts Fragment at byte 64 after
Routing. Mark only the last span CE and deliver it first. Compare the
result with the once-forwarded whole packet carrying the combined mark.
Forwarding at one remaining hop must return expiry without changing bytes.

| Target under `@rattler_ip//` | Use |
|---|---|
| [packet:rattler_packet](../packet/src/lib.rt) | `parse`, `Packet::emit_into`, `build`, `build_ipv4`, `walk`, `extension`, `forward` |
| [forward:rattler_forward](../forward/README.md) | Standalone checksum, word replacement, hop decrement |
| [datagram:rattler_datagram](../datagram/src/lib.rt) | `fragment`, `part`, synchronous `reassemble` |
| [fragments:rattler_fragments](../fragments/README.md) | Span planning and bounded streaming slots |
| [radix:rattler_radix](../radix/README.md) | `Radix::new(&prefixes)`, then `lookup(destination)` |

Use one immutable index per routing snapshot. Keep packet storage alive
for the duration of a borrowed view. `parse` validates structural lengths.
Check the IPv4 header checksum separately when receiving locally.
For IPv6 invoke `walk` with an explicit limit and enforce local option
and protocol policy before dispatch. Noninitial fragments have no
independently parseable transport header.

For direct IPv4 transmission in the source tree, use
`build_ipv4(src, dst, ttl, proto, id, df, options, payload)` with
`Ipv4Addr` endpoints. This API was added after the 0.6.0 archive.
Check that the complete datagram fits the IP MTU and choose a nonzero TTL.
When DF is clear, use a unique ID for each source, destination and
protocol within the maximum datagram lifetime. The builder computes
the checksum after setting both fields. Keep `build` for zero-ID,
DF-clear templates, including input to source fragmentation.

Only a source should fragment IPv6. Call `fragment` only when the packet
is larger than the chosen IP MTU. Pass a unique ID for that datagram.
A forwarding router must handle an oversized IPv6 datagram according to
its own Packet Too Big policy. For streaming receivers, cap both the
number of slots and the sum of their capacities, key by routing domain
as well as the library key, and expire incomplete IPv6 datagrams within
60 seconds of the first arrival. Keep atomic IPv6 fragments out of the
slot table.

## Forwarding fragments

Since the 0.6.0 archive, IPv6 reassembly permits varying Fragment Next
Header values. DCCP-Listen is recognized with X set and Data Offset
of at least five words.

For encapsulation, the first IPv6 fragment must hold the inner IPv4
header including options, the inner IPv6 base header or the first eight
bytes of ESP. At an IP MTU of 1,280, the outer IPv6 and Fragment headers
consume 48 bytes. With 1,208 bytes of Destination Options only 24 bytes
remain. Both sender and receiver reject that split for inner IPv6.
With 1,192 bytes of options the entire 40-byte header fits.
Validate inner packets and IPsec separately after reassembly.
Enforce first-fragment bounds for other opaque protocols at the caller.

The packet and batch call signatures are unchanged. A streaming caller
can use `FlowKey::is_ipv4()` to select a family-specific budget. Account
for options and extension headers before allocating the slot.

1. At the source, pass the IP MTU without the link header. IPv4 requires
   a valid header checksum, a 16-bit ID and clear flags and offset.
   IPv6 takes a 32-bit ID and rejects an existing Fragment header.
   The sender allows up to seven extensions and inserts Fragment
   after the last Hop-by-Hop or Routing header, or immediately
   after the base header if neither occurs. The first aligned span must
   hold the remaining extensions and the supported upper-layer header.
   Handle `NoSpace` if the MTU cannot accommodate that span.
2. At the hop, call `forward` once on each fragment. On any error the
   bytes remain unchanged. A structurally valid packet with TTL or Hop
   Limit zero or one expires. Keep expired fragments out of the receiver
   batch. The caller must validate the original packet before any ICMP
   response. IPv4 expiry precedes checksum verification. Even on
   `Expired`, check `rattler_forward::checksum(packet.header()) == 0`
   on the original parsed header, including options. Silently drop a
   bad checksum. Apply ICMP error suppression before sending Time
   Exceeded, including for noninitial fragments and ICMP errors.
3. If the queue signals congestion, apply the external marking rules
   below after a successful hop. Otherwise pass the forwarded bytes on
   unchanged.
4. At the destination, pass all fragments of one datagram to `reassemble`
   exactly once in any order. The batch limit is 8,192 fragments. IPv6
   receive traversal allows eight extensions including Fragment. Use
   `part` to locate the actual Fragment header in a streaming receiver.
   For IPv6, group fragments by addresses and ID. Restore Next Header
   from offset zero even when another fragment arrives first. In 0.6.0,
   differing Next Header values were incorrectly treated as separate keys.
   Dispatch to a transport only after reconstruction and validation.

The [overlap policy](../fragments/README.md#overlap-policy) rejects even
identical duplicates. For IPv4 this is a strict receiver policy. For
IPv6 the receiver forgoes the optional exception for exact duplicates.
On `Overlap`, discard any associated header and ECN state alongside the
closed slot. Never combine bytes from competing fragments.

### External congestion marking

`forward` preserves ECN. [`notify`](../datagram/specs/Hop.antt) models a
change by the network in AnTT. The caller supplies the queue policy and
any code that writes the mark. Only mark ECT(0) or ECT(1) traffic.
Preserve existing CE and never turn Not-ECT into ECN-capable traffic.
Use zero-based offsets from the start of the IP packet.

| Family | Set CE on a selected fragment |
|---|---|
| IPv4 | OR byte 1 with `0x03`. Clear bytes 10 and 11, run `checksum` over the full IHL-sized header including options, and write the result there in network byte order. |
| IPv6 | OR byte 1 with `0x30`. Preserve DSCP and the flow label. There is no IPv6 header checksum. |

The [batch receiver](../datagram/src/lib.rt) retains CE even when only
a noninitial fragment was marked. Without CE it uses the offset-zero
ECN value, including when
ECT(0) and ECT(1) coexist. Mixing Not-ECT with any ECN-capable fragment
rejects the batch. For streaming, track ECN alongside the payload slot
on every accepted fragment. Apply the same rules before calculating
the final IPv4 checksum.

### Comparing the two paths

For an integration check, reassemble an untouched copy of the sender
batch, forward that whole datagram once and apply CE if any received
fragment carries it. Compare every byte with the reassembled forwarded
fragments. Using the untouched batch accounts for the sender-assigned
IPv4 ID and the new checksum. Do not decrement the received result again.

Use the [IPv4 theorem](../datagram/specs/EndToEnd.antt) with its
[forwarding and delivery conditions](RFC.md). The [IPv6 theorem](../datagram/specs/IPv6.antt)
covers every successful IPv6 split, including extensions on either side
of Fragment. At Hop Limit 0 or 1 every emitted frame expires. Loss,
duplicates and unequal hop counts fall outside the comparison.

## Upgrading from 0.5

Public Qedran signatures are unchanged. For AnTT clients constructing
`Split` directly, supply the new `route6` field for IPv6. Callers using
the `fragment.split` postcondition receive that evidence automatically.

## Upgrading from 0.2

The packet and batch signatures are unchanged. Consumers can now use
`Reassembly::ready()` to check a slot in constant time. Keep the deadline
check in the caller. Readiness says nothing about elapsed wall time.
On IPv6, the sender and receiver both check the first fragment for the
UDP-Lite header, SCTP common header and DCCP header including its options.
A partial or impossible header that used to pass as opaque can now fail.
Validate transport semantics and checksums after reconstruction.

## Release history

Version 0.6.0 left HOP NOS Core unchanged.

<a name="planned-integration-with-rattler-nos"></a>

## Planned integration with Qedran NOS

The examples above exercise library calls. Integration with Qedran NOS
still needs a test on an isolated router. Keep the strict IPv4 policy
adapter separate from packet handling. Partition live slots by routing
domain and ingress policy, then check the source, destination and ID
via the slot API. For IPv4 also check Protocol.
Apply the same resource limits to traffic destined for the control plane.
The [batch proof](../datagram/README.md) covers one caller-selected batch.
It cannot identify which tenant owns an incoming packet.
