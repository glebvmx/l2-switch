# Stand evidence

The development checkpoint is [3f32bbb7b6c1731e2bc07368a44594a98f24a0cb](https://github.com/glebvmx/rattler-switch/commit/3f32bbb7b6c1731e2bc07368a44594a98f24a0cb). The stand verified the commit with `REUSE_CHECKED=1` after checking the changed proof inputs with strict Bazel targets. A [seven-file digest list](3f32bbb.sha256) identifies the retained reports and manifests. Log hashes identify this run, including its timing and guest nonce. They will vary between runs.

| Scope | Result on the stand |
|---|---|
| Toolchain | [Six original inputs](../ci/inputs.sha256) matched, including both Control A executables and both released library archives |
| Standalone AnTT | `accepted`, 3,618 declarations across 122 modules including dependencies, no rejected declarations or unchecked libraries, zero trusted assumptions in `trust.assumed` |
| Native arithmetic | `trust.clean=false` with the declared `nat` extension. The checker trusts native arithmetic. [Report checks](../ci/report/main.go) enforce the expected extension and reject reported assumptions |
| Rattler | [Eight probe digests](../ci/proofs.sha256) and [31 switch digests](https://github.com/glebvmx/rattler-switch/blob/3f32bbb7b6c1731e2bc07368a44594a98f24a0cb/ci/switch.sha256) matched. The latter include theorem, typing and contract objects, compiled AnTT modules, and the linked driver theorem and verdict |
| Linked client | Executable and verdict byte-identical, SHA-256 `2e95bec0cb17776dca53afc53ebc9fa71bef188205438ac256da626c5f314e9e`. No listed foreign axioms. The executable was unchanged by the later mathematical lemmas |
| Negative checks | Expected rejection of a false interval endpoint and of delivery between two isolated ports at the selected goals |
| Harness | All 1,000 seeds, 51,000 transitions and complete FDB snapshots matched. Seven topology fixtures plus wire, management, ACL and stream cases passed without skips |
| Linux | 18 guest events passed for the [fixed profile](https://github.com/glebvmx/rattler-switch/blob/3f32bbb7b6c1731e2bc07368a44594a98f24a0cb/integration/PROFILE.md). See also the [initial experiment](../integration/EVIDENCE.md) |
| Performance | [36 observations](../benchmarks/README.md) using the same driver bytes. Timing is outside the proof and pass criteria |

The digest of the seven-file list is `3ac52e9844b495f7c6f6404ad046baa99428333396d2b055c1930b2e4e675a13`. The records identify the artifacts under the stand's `verify/evidence/<commit>/` directory. The public tree contains sources and checksums. A digest alone cannot replace checking the corresponding proof.

## Reproduce

Use a clean checkout of the desired commit. Review the source and [external requirements](../PROOFS.md#stand-prerequisites). Use a dedicated unprivileged Linux amd64 account, no infrastructure credentials and a separate private stand directory. Provision the pinned compiler pair, original Go archive and Bazel tool, as well as the offline Bazel cache and distdir listed in the input manifest. The Go archive is extracted into a temporary directory and the module proxy is disabled. The stand never downloads the pinned compiler.

1. Restore the entire guest package cache or fetch the locked Debian archives with `vm/prepare.sh fetch "$VM_CACHE" vm/debian.lock`. [Guest preparation](../vm/README.md) is the only networked setup required after provisioning the toolchain.
2. Supply the retained guest test executable matching the digest in [the stand script](../ci/switch.sh) and verify its [inputs](../ci/guest-inputs.sha256). For an independent checkout the original Go invocation and options are in the [experiment record](../integration/EVIDENCE.md). The [31-frame test](../integration/EVIDENCE.md#endpoint-vlans-and-maximum-payload) uses a different binary. Restore the matching binary for a repeat run.
3. Set `STAND`, `VM_CACHE`, and `GUEST_TEST` to absolute paths outside the checkout. Run the commands below. Use `REUSE_CHECKED=1` on a populated stand to require up-to-date Bazel actions for successful targets. A fresh verification uses the standard strict build with the same pins.

```sh
export STAND VM_CACHE GUEST_TEST
export EXPECTED_SHA=$(git rev-parse HEAD)
bash ci/stand.sh
cat "$STAND/verify/evidence/$EXPECTED_SHA/verified"
```

A missing dependency, unexpected hash, unproved check, successful negative fixture, skipped test, mismatch or missing guest result blocks the stand status. The final marker is written once after a clean-tree recheck. Preserve evidence for repeat use. Never execute an unreviewed pull request on this stand. GitHub Actions performs the portable subset only.

For a single reproducible trace, use the checked binary from the stand.

```sh
export RATTLER_DRIVER="$STAND/verify/output/execroot/_main/bazel-out/k8-fastbuild/bin/driver/driver"
go test -count=1 ./sim -run '^TestDifferential$' -args -seed=42 -traces=1
```

A mismatch prints a reduced JSON trace. Save that event list as a file and replace the seed and trace-count arguments with `-trace=/path/to/events.json`.

## External module

The [separate consumer](../example/README.md) used a new root module and output directory against a clean checkout of the same development commit. It proved `main ≡ 0` for initialization, a tick and a rejected empty frame. The executable matched its verdict, had no listed foreign assumptions and exited zero. After the run all 29 non-driver digests in the switch manifest matched the artifacts under `external/rattler_switch+/`. The [consumer inputs](client.sha256) use paths relative to the staged client directory. The [consumer artifacts](external.sha256) use paths relative to its Bazel bin directory. This experiment used a local source override. A separate release gate checks the eventual source archive.
