# Evidence matrix

All rows below are open obligations for the first release. A checked row requires an exact statement, domain, implementation contract and matching machine-check evidence. Topology exploration and Linux measurements have separate status.

| ID | Required claim |
|---|---|
| P01 | Ethernet II parse and serialize round trips on the valid domain |
| P02 | Bounds and arithmetic safety on all inputs |
| P03 | Output membership and VLAN preservation |
| P04 | No reflection without hairpin |
| P05 | No disabled or blocked output |
| P06 | Isolated port separation |
| P07 | FDB uniqueness by VID and MAC |
| P08 | Learning, refresh, move and full-table behavior |
| P09 | Exact expiration and survival of live entries |
| P10 | Correct destination selection for every address class |
| P11 | Ingress and per-copy egress policy enforcement |
| P12 | Deterministic state and ordered outputs |
| P13 | Atomic validated configuration and rejection |
| P14 | Every output satisfies all forwarding constraints |
| P15 | Every eligible output occurs exactly once |
| P16 | Invariants at every prefix of every finite event sequence |

Soundness alone is consistent with dropping every frame. Completeness requires an independently defined eligibility predicate and a proof of positive delivery when a candidate qualifies. P16 needs initialization and preservation on each event, including failed configuration changes.

## Trusted base and limits

Follow the [Rattler threat model](https://github.com/glebvmx/rattler/blob/3237c1496bb7566637d2bacf51c67d8c984d4e56/rattle/docs/THREAT_MODEL.md). Trust includes the AnTT kernel, elaborator, enabled native operations and cache handling, source lowering to MIR, contract interpretation, formal semantics, library contracts, bootstrapped tools, build rules and machine models. Check the actual linked verdict for assumptions. Resource exhaustion can abort execution.

No claim extends to Go, TAP, the host kernel, physical delivery, topology convergence or global loop freedom. Protocol interpretation and external state inputs require separate review.

## Stand prerequisites

Use an exclusive, clean Linux x86-64 AVX2 workspace with tools outside the repository. Set `STAND` to a directory containing the exact paths in [the input manifest](ci/inputs.sha256). Verify the manifest against independently reviewed sources.

- Restore the [Control A pair](https://github.com/glebvmx/rattler/blob/256d6d17c77efbc04f4a104b985e787e0773b542/ci/stand/compiler.sha256) in a clean checkout of Rattle at `3237c1496bb7566637d2bacf51c67d8c984d4e56`. These retained tools are external prerequisites. A fresh compiler build does not identify the reference pair.
- Use [Bazel 9.3.1](https://releases.bazel.build/9.3.1/release/bazel-9.3.1-linux-x86_64) and the [pinned Go archive](https://github.com/glebvmx/rattler/blob/256d6d17c77efbc04f4a104b985e787e0773b542/docs/inputs/artifacts.tsv).
- Keep the original source archives for [rattler-stp 0.1.0](https://github.com/glebvmx/rattler-stp/releases/tag/v0.1.0) and [rattle_net_acl 0.0.2](https://github.com/glebvmx/rattle-acl-engine/releases/tag/v0.0.2). Later ACL Engine versions have separate version numbers.

Run `EXPECTED_SHA=$(git rev-parse HEAD) bash ci/stand.sh` after verifying the commit. Provision the offline Bazel repository cache at `$STAND/verify/cache` and use a fresh output root on first use. The verifier compares the installed and Bazel-selected compiler bytes, checks the pinned theorem digests, compares the executable to its verdict and runs it. It then requires the false interval postcondition to fail at the expected goal. The result under `verify/evidence/` is specific to the selected commit. Preserve original results and check matching evidence before considering another run.

### Integration control

The [linked probe](probe/src/main.rt) checks the inclusive upper endpoint 443, its successor and the root chosen by a single bridge with no ports. The [negative fixture](tests/false_range/src/main.rt) claims that the upper endpoint is excluded. These clients test dependency compatibility. Neither proves a forwarding property. The eight identities in [the proof manifest](ci/proofs.sha256) cover the two top-level libraries and the probe. The binary verdict also checks its linked dependencies. The lock file starts from the published STP module's Bazel 9.3.1 resolution.
