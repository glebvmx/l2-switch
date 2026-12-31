#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
export LC_ALL=C
[[ ${EXPECTED_SHA:?} =~ ^[0-9a-f]{40}$ ]]
test "$(git rev-parse HEAD)" = "$EXPECTED_SHA"
git diff --exit-code HEAD --
for name in LICENSE NOTICE CONFORMANCE.md DESIGN.md PROOFS.md ROADMAP.md README.md README.ru.md SECURITY.md; do
    test -s "$name"
done
for script in ci/*.sh vm/*.sh vm/init example/check.sh; do bash -n "$script"; done
awk 'NF != 2 || length($1) != 64 || !/^[0-9a-f]+  / || seen[$2]++ {bad=1} END {exit bad || NR != 6}' ci/inputs.sha256
for id in $(seq -w 1 16); do
    test "$(grep -c "^| P$id |" PROOFS.md)" = 1
done
# Defense in depth. Only the isolated run checks actual contracts and verdicts.
if git grep -nE '(unproved(_tests)?|axioms?|proved|sliced|proves_on_build)[[:space:]]*=' -- '*BUILD.bazel' ||
   git grep -nE '^[[:space:]]*(pub[[:space:]]+)?axiom[[:space:]]' -- '*.antt'; then
    echo 'Disallowed proof override' >&2
    exit 1
fi
sha256sum -c --strict ci/guest-inputs.sha256
awk 'NF != 2 || length($1) != 64 || !/^[0-9a-f]+  / || seen[$2]++ {bad=1} END {exit bad || NR != 96}' ci/switch.sha256
for module in Roundtrip StateBits Partner RecordPdu Current Expired Port Updates Transmit Aggregation MuxBinding RestoreGate MuxOperation Availability; do
    grep -Fxq "pub mod $module" lacp/specs/Lib.antt
    grep -Eq "^[0-9a-f]{64}  lacp/lacp\.contracts\.cache/Rattle-lacp-specs\.$module\.oantt$" ci/switch.sha256
done
grep -Fxq 'pub mod Roundtrip' lldp/specs/Lib.antt
grep -Fxq 'pub mod Lifetime' lldp/specs/Lib.antt
grep -Eq '^[0-9a-f]{64}  lldp/lldp\.contracts\.cache/Rattle-lldp-specs\.Roundtrip\.oantt$' ci/switch.sha256
grep -Eq '^[0-9a-f]{64}  lldp/lldp\.contracts\.cache/Rattle-lldp-specs\.Lifetime\.oantt$' ci/switch.sha256
grep -Fxq 'pub mod Index' fdb/specs/Lib.antt
grep -Eq '^[0-9a-f]{64}  fdb/fdb\.contracts\.cache/Rattle-fdb-specs\.Index\.oantt$' ci/switch.sha256
for module in Roundtrip Priority RootChoice Roles Sync Timers Transitions TopologyChange Targets Framing Reception Arrival Fresh Pending Agreement AgreementFrame Transmit Wait ExchangeTrace Receipt AgreementStepProof Confirmation ConfirmedTc ConfirmedTargets Propagation FlushMap Forest LagElection; do
    grep -Fxq "pub mod $module" rstp/specs/Lib.antt
    grep -Eq "^[0-9a-f]{64}  rstp/rstp\.contracts\.cache/Rattle-rstp-specs\.$module\.oantt$" ci/switch.sha256
done
for module in FlushCommands FlushEffect LagLink; do
    grep -Fxq "pub mod $module" bridge/proofs/Lib.antt
    grep -Eq "^[0-9a-f]{64}  bridge/bridge\.theorem\.cache/Rattle-bridge-crate-proofs\.$module\.oantt$" ci/switch.sha256
done
for module in Projection Transition Staged Coverage Completion; do
    grep -Fxq "pub mod $module" topology/specs/Lib.antt
    grep -Eq "^[0-9a-f]{64}  topology/topology\.contracts\.cache/Rattle-topology-specs\.$module\.oantt$" ci/switch.sha256
done
for crate in bridge control ethernet fdb lacp lldp policy ports rstp topology vlan; do
    grep -Fxq '#![total]' "$crate/src/lib.rt"
done
# The external client copies these inputs into a separate module root.
while read -r digest name; do
    case "$name" in
        MODULE.bazel.lock|.bazelrc|.bazelversion) path=$name ;;
        BUILD.bazel|MODULE.bazel|src/main.rt|proofs/Lib.antt) path=example/$name ;;
        *) exit 1 ;;
    esac
    printf '%s  %s\n' "$digest" "$path" | sha256sum --strict -c -
done < evidence/client.sha256
test "$(wc -l < evidence/client.sha256)" = 7
