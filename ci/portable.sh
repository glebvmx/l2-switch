#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
export LC_ALL=C
[[ ${EXPECTED_SHA:?} =~ ^[0-9a-f]{40}$ ]]
test "$(git rev-parse HEAD)" = "$EXPECTED_SHA"
git diff --exit-code HEAD --
for name in LICENSE NOTICE DESIGN.md PROOFS.md ROADMAP.md README.md README.ru.md SECURITY.md; do
    test -s "$name"
done
for script in ci/*.sh; do bash -n "$script"; done
awk 'NF != 2 || length($1) != 64 || !/^[0-9a-f]+  / || seen[$2]++ {bad=1} END {exit bad || NR != 6}' ci/inputs.sha256
for id in $(seq -w 1 16); do
    test "$(grep -c "^| P$id |" PROOFS.md)" = 1
done
