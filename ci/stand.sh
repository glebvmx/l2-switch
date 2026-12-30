#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Run in a clean, reviewed clone. Inputs and outputs live outside the clone.
set -euo pipefail
umask 077
root=$(pwd -P)
stand=$(realpath -e "${STAND:?set STAND to the input root}")
[[ "$stand/" != "$root/"* ]]
exec 9>"$stand/switch.lock"
flock -n 9 || { echo 'switch stand busy' >&2; exit 1; }
bash ci/portable.sh
test -z "$(git ls-files --others)"
(cd "$stand" && sha256sum --strict -c "$root/ci/inputs.sha256")
test "$(git -C "$stand/toolchain/tree" rev-parse HEAD)" = 3237c1496bb7566637d2bacf51c67d8c984d4e56
git -C "$stand/toolchain/tree" diff --exit-code HEAD --
test "$(git -C "$stand/toolchain/tree" ls-files --others)" = "$(printf "%s\n" rattle/build/cargo/release/antt rattle/build/rattle)"
printf 'Verified inputs for %s, manifest %s\n' "$EXPECTED_SHA" "$(sha256sum < ci/inputs.sha256 | cut -d' ' -f1)"
source ci/probe.sh
cmp ci/proofs.sha256 "$out/proofs.sha256"
source ci/switch.sh
(cd "$stand" && sha256sum --strict -c "$root/ci/inputs.sha256")
bash ci/portable.sh
test -z "$(git ls-files --others)"
printf '%s evidence=%s\n' "$EXPECTED_SHA" "$(sha256sum < "$out/results.sha256" | cut -d' ' -f1)" >"$out/verified"
cat "$out/verified"
