# Linux bridge comparison on Debian 13 amd64

`TestLinuxBridge` passed on the isolated Ryzen stand on 2026-12-30 at
18:19:22 UTC+03:00. The guest test took 3.13 seconds. All 18 ingress events
matched the [original profile](https://github.com/glebvmx/rattler-switch/blob/3f32bbb7b6c1731e2bc07368a44594a98f24a0cb/integration/PROFILE.md) on both paths. This includes every
egress byte, destination port, copy count and the full dynamic forwarding
table after each event. Eight dynamic entries remained at the end. The
runner exited with status zero after receiving exactly one matching guest
result and observing a clean QEMU exit.

The driver and Go harness correspond to commit
`4fcc81434e38e15fa365400603d18958d6fc717e`. The integration test and VM
scripts were separate draft inputs when this check ran. Their digests
below identify what ran. The commit in the result line identifies the
driver revision. This check covers the shared profile only.

## Retained evidence

The stand retains the original binary, build manifest and raw serial log
under `vm-preflight/build.8kfRCZ/`. SHA-256 digests identify the exact bytes.

| Input or result | SHA-256 |
|---|---|
| Driver | `2e95bec0cb17776dca53afc53ebc9fa71bef188205438ac256da626c5f314e9e` |
| `bridge.test` | `eb296a13813004505f6165c717f57dfa7e34ac7ebf94348a3365a03d681b8ca4` |
| `inputs` | `9ab3143ef7e1110991004ef503d4983ed57b2b02dca7f7497789a1b74e5033bf` |
| `linux.M7pcqk.log` | `767f6fcea5cfe4b3b3dc7a272bbbdef88eec7927a1817e6f216a74e09005b505` |
| `integration/PROFILE.md` before the run | `743b3cf69b4a9aeab0043408251a485deef4b62ffe8941fd0473105ce54d5596` |
| `integration/bridge_linux_test.go` | `0fdafc77ff367ca69737afb89c092f34b3c9b8064c6acf327a6c87928d526d0d` |
| `integration/io_linux_test.go` | `99728e17aec4960a52c19231d43732137dac993b6bd76bab2dbc160411ca72ef` |
| `vm/debian.lock` | `3cc1268b5456a6ed37c56625cda095dc28f3387c56360833ebf79908378b8fd6` |
| `vm/run.sh` | `f96cf23d74463f7fa217976e9b6f32956df900723286777caa7a4e2db5679376` |
| `vm/init` | `e7c609198d36c6913f9ccb4d2059c23243f35e2707203b32d1f99c459c57a324` |
| `vm/packages.sh` | `f871f023a4f948835baa0f0e444d0fbaa0d86fcdf8dcf348e922797ea993121e` |

The test binary was built once after replacing a missing Go syscall
constant with the Linux UAPI value for PACKET_AUXDATA. The failed compile
produced no binary. The successful build used Go 1.27.5, linux/amd64 v1,
CGO disabled, the local toolchain and no module proxy. Its build arguments
were `test -mod=readonly -trimpath -buildvcs=false -c -o build.8kfRCZ/bridge.test ./integration`.

QEMU 10.0.13 ran the guest under TCG with two virtual CPUs, 1024 MiB RAM
and `-nic none`. The guest used Linux 6.12.122+deb13-amd64 and iproute2
6.15.0. The bridge, veth pairs, TAP devices and packet sockets existed
only in the guest. This run used the driver above. The separate platform
probe played no part in this comparison.

## Repeating the comparison

Use the retained artifacts after checking their SHA-256 digests. Set
`WORK` to the directory containing the verified Debian archive cache,
`TEST_BINARY` to the retained `bridge.test` and `DRIVER_BINARY` to the
pinned driver. From the repository root, run the following command.

```bash
vm/run.sh "$WORK" vm/debian.lock 4fcc81434e38e15fa365400603d18958d6fc717e \
    "$TEST_BINARY" "$DRIVER_BINARY" TestLinuxBridge
```

The recorded final line was

```text
RATTLER_VM_RESULT commit=4fcc81434e38e15fa365400603d18958d6fc717e test=TestLinuxBridge status=PASS exit=0
```

## Port flush comparison

The [extended profile](https://github.com/glebvmx/rattler-switch/blob/6dfe1c55b0bdbbe785fb07474d8ea191a88f5cd6/integration/PROFILE.md) passed on the same isolated stand at
commit `6dfe1c55b0bdbbe785fb07474d8ea191a88f5cd6`. After 18 frames the
controller flushed port 3 on both paths. Five of eight dynamic entries
remained. The next five frames exercised flooding on two VIDs, a moved MAC
and relearning. Both paths ended with six entries. The test supplies the
command directly and uses static port states throughout.

The stand retains these development inputs and results in `development/v0.1.2/`.
Use the same command above with this commit and its corresponding binaries.
The guest build used the same Go options and the [updated inputs](https://github.com/glebvmx/rattler-switch/blob/6dfe1c55b0bdbbe785fb07474d8ea191a88f5cd6/ci/guest-inputs.sha256).

| File | SHA-256 |
|---|---|
| `driver` | `befa4a76bf890b596a14899ebe65c7215a9b0b96ff17437a242c9ccc2eff0ff8` |
| `bridge.test` | `8796e02fd01e4fe37e46af85d44e2abae7892fe6b79b84ad103646d5c4c2e929` |
| `guest-check.log` | `e30fcabd0d97049348183cf09a2c8ee967d9c4123bae800a49ce70219389a614` |

## Endpoint VLANs and maximum payload

The [31-frame test](https://github.com/glebvmx/rattler-switch/blob/607e124ea6154d3d540dcfbba09f025ceea712cb/integration/bridge_linux_test.go) passed inside QEMU with `-nic none` on the locked Ryzen stand at
`607e124ea6154d3d540dcfbba09f025ceea712cb`. The [profile](https://github.com/glebvmx/rattler-switch/blob/607e124ea6154d3d540dcfbba09f025ceea712cb/integration/PROFILE.md) adds VIDs 1 and 4094 to both trunks. The extra eight frames test broadcast, tagged unicast in both directions and suppressed same-port hits. The unicast payloads are 1499 and 1500 bytes. Both retain PCP 7 and DEI 1. TAP, Linux bridge and the driver agreed on every output. Both tables ended with ten dynamic entries after one flush.

The guest test was built once with the Go options above and the [new inputs](https://github.com/glebvmx/rattler-switch/blob/607e124ea6154d3d540dcfbba09f025ceea712cb/ci/guest-inputs.sha256). The driver was reused from [its source revision](https://github.com/glebvmx/rattler-switch/blob/e0e0a0ef581911824323c64d18606836e0448989/driver/src/main.rt). For replay use the command above with this test commit and the following files under `development/`.

| File | SHA-256 |
|---|---|
| `v0.1.43/driver` | `b863d60d1c59b844b1c4be3f0f8385f37ad544afd20efa641b5ebb483f021c72` |
| `v0.1.44/guest-inputs.sha256` | `3f047d5ee733892dd185c3610a8e2766f4f7f61960a18a8b4f866d16fb52bcf9` |
| `v0.1.44/bridge.test` | `b517582fa7d5a65dd66ffb6477f3d097a8b8de3f9fbea1bb1d217123205ddd5d` |
| `v0.1.44/guest-check.log` | `12d5799fbbbf617553d0b3e171af081169a9df0ec982d247d96dcf153e2ab416` |
