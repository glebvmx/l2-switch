# Isolated L2 test

Use Debian 13 amd64, an unprivileged user and a private executable working directory. Required utilities are Bash, APT, the Debian keyring, dpkg, coreutils, findutils, grep and gzip. Supply self-contained linux/amd64 test and driver binaries. The guest uses TCG, two virtual CPUs and 1024 MiB of RAM. It requires neither KVM nor a system QEMU installation.

## Prepare the cache

Use the approved pins in `vm/debian.lock`. Fetch missing archives and verify the cache.

```bash
vm/prepare.sh fetch .vm vm/debian.lock
vm/prepare.sh check .vm vm/debian.lock
```

For a complete cache use only `check`. Checking and execution work offline. Verify the lock file and allow only one writer to the cache.

For a planned package change, prepare a separate candidate.

```bash
vm/prepare.sh resolve .vm .vm/candidate.lock
```

Only `resolve` and `fetch` use the network. For resolution, APT checks the signed trixie, trixie-updates and trixie-security indexes, resolves dependencies against an empty installed package database and downloads archives into the project with `--download-only`. It skips installation and maintainer scripts. The lock records host or guest group, name, version, architecture, SHA-256 and URL. Resolution refuses to overwrite an existing lock.

Review the candidate before pinning it. Retain `.vm/debs` in trusted storage. Debian may remove older versions from its main mirror. Use the saved URLs or restore the original archives by pinned SHA-256. Never substitute another version or checksum after a failure.

## Run

```bash
vm/run.sh .vm vm/debian.lock "$COMMIT_SHA" "$TEST_BINARY" "$DRIVER_BINARY" "$TEST_NAME"
```

Supply a full 40-character lowercase hexadecimal commit ID and one top-level Go test name. The caller verifies binary provenance. The script prints SHA-256 values for the two binaries and lock file. The commit argument identifies the run.

The script verifies archive digests before extraction and keeps temporary files private under `.vm`. The initramfs includes ip, bridge, BusyBox, kmod, kernel module dependencies, the test and driver. The host uses only `modprobe --show-depends` with the guest directory and kernel version to resolve modules. Module loading and network changes occur in the guest. QEMU runs with `-cpu max -nic none`, without disks, shared directories or a monitor.

The guest test receives the ELF path through `RATTLER_DRIVER`. It launches the driver, creates TAP and veth devices, configures the Linux bridge and checks frame delivery. The runner checks test completion. Forwarding assertions belong to the test.

The Go timeout is 120 seconds. QEMU has 300 seconds plus a five-second termination grace period. Kernel failure, a skipped test or subtest, missing test, QEMU error and missing or duplicate guest acknowledgements all fail the run. CI requires exit code zero and a final line of `RATTLER_VM_RESULT commit=<SHA> test=<name> status=PASS exit=0`. This assumes trusted test and driver binaries.

## Stand checks

Before enabling CI, verify real trixie packages, kernel boot, devices, modules, driver startup and the end-to-end test. Check rejection of an incorrect SHA-256 in a disposable lock copy and of a nonexistent test name. These checks require no guest network or host directory sharing.
