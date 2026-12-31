# Rechecking a revision

## Hosted checks

Run `ci/public` with Go 1.27.5 on Linux. [GitHub Actions](../.github/workflows/ci.yml)
checks out the exact PR head or main commit and verifies the Go archive.
This job verifies the input manifest, formatting, Go oracle tests, benchmark
fixture tests, sample consistency and recorded digests. It does not run AnTT.

## Stand verification

The separate `rattler-ip/stand` commit status records a successful
`ci/verify` for a reviewed checkout on a trusted Linux x86-64 AVX2 machine.
A maintainer posts this status after comparing the checkout with the
commit before and after the run. Public PRs cannot schedule work there.
A changed head requires its own check. Keep the logs with that revision.

Use Bash, coreutils, flock, Git, OpenSSL, an executable temporary
directory, the real Bazel 9.3.1 binary and Go from [toolchain](stand/toolchain).
Use a trusted copy of the
[Rattler tree](https://github.com/glebvmx/rattler/tree/625e6aad8840fc38b11b022cb30f152ca87b94c8/rattle)
with its matching [compiler and AnTT](stand/compiler.sha256). The
upstream source revision is also recorded in `stand/toolchain`.
The IP release does not redistribute the compiler. To bootstrap it, follow
[Rattler's instructions](https://github.com/glebvmx/rattler/blob/625e6aad8840fc38b11b022cb30f152ca87b94c8/rattle/README.md#building-from-source)
in a separate toolchain workspace. Verify the resulting identities before
using them. Supply a prepopulated Bazel repository cache for the locked
dependencies. The repository disables downloads and network access in
Linux build sandboxes.

```bash
export RATTLE_ROOT=/absolute/path/to/rattler/rattle
export BAZEL_ROOT=/absolute/path/to/private/bazel
export BAZEL_CACHE=/absolute/path/to/private/repository-cache
export GOTOOLCHAIN=local GOWORK=off GOPROXY=off GOENV=off
mkdir -p "$BAZEL_ROOT"
ci/public
ci/verify
```

The verifier acquires a lock, checks pins and uses one Bazel job.
It reconstructs the Git tree of the entire Rattle source module before
and after verification using a private temporary object store. The
expected tree is `git rev-parse "$RATTLER_REV:rattle"` in the Rattler
repository. Use a clean export, preserving executable bits and symlinks.
Only the generated top-level `build/` is excluded. The compiler and AnTT
in that directory have separate SHA-256 pins. Extra output links or
untracked source files will change the tree and fail verification.
The verifier requires all seven executable verdicts to match their corresponding
binaries byte for byte, checks the artifact hashes, runs the consumer
and the full Go suite, then runs three differential fuzzers for 30 seconds each.
The fuzzer limits minimization of each new input to one second.
A positive control and ten negative controls exercise proof rejection.
The mutations cover Hop Limit serialization, ECN propagation, refusal of
a two-fragment batch and premature rejection of an IPv4 packet at TTL 2.
Two more reject an otherwise valid IPv6 Routing header and raise the
SCTP common header minimum from 12 to 13 bytes. The final pair rewrites
the wrong Next Header field after Routing and permits a short first
fragment after extensions. See [PROOFS.md](../PROOFS.md).

For changes to verifier inputs, inspect the diff of `ci/inputs` against
[inputs.sha256](stand/inputs.sha256). Update the manifest for the reviewed
change. Changes to proof outputs require a fresh investigation and reviewed
pins. Never accept a new digest simply to make a check pass.

## Release consumer

After merge and both checks, reserve the version and archive the approved
commit once with `ci/package "$COMMIT" "$NEW_DELIVERY_DIR"`. Preserve the
resulting digest separately. Verify that exact file in a new Bazel module.

```bash
ci/consumer "$NEW_DELIVERY_DIR/rattler_ip-0.6.2.tar.gz" "$RELEASE_SHA256" "$NEW_WORKSPACE"
```

Use absolute paths. This checks the archive's identity, external module
label, consumer verdict and all seven examples. Reuse the same archive for
delivery and any later verification.
