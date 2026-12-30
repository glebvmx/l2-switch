# SPDX-License-Identifier: Apache-2.0
source ci/build.sh
out="$work/evidence/$EXPECTED_SHA"
mkdir -p "$out"
test ! -e "$out/verified"
reuse=()
if [[ ${REUSE_CHECKED:-0} = 1 ]]; then reuse=(--check_up_to_date); fi
build "${reuse[@]}" //probe:probe
cmp "$tools/tree/rattle/build/rattle" "$bin/external/rattle+/rattle"
(
    cd "$bin"
    for crate in external/rattler_stp+/stp external/rattle_net_acl+/rattle_net_acl; do
        for ext in theorem typing contracts; do
            test -s "$crate.$ext"
            sha256sum "$crate.$ext"
        done
    done
    test -s probe/probe.theorem
    test -s probe/probe.verdict
    cmp probe/probe probe/probe.verdict
    test ! -s probe/probe.verdict.axioms
    sha256sum probe/probe.theorem probe/probe.verdict
) > "$out/proofs.sha256"
"$bin/probe/probe"
if build //tests/false_range:false_range >"$out/false_range.log" 2>&1; then
    echo 'Accepted false interval postcondition' >&2
    exit 1
fi
grep -q 'Checking the theorem of .*:false_range failed' "$out/false_range.log"
grep -q 'goal returns, line .*result ≡ 1' "$out/false_range.log"
grep -q 'found 1 error' "$out/false_range.log"
(cd "$bin" && sha256sum --strict -c "$out/proofs.sha256")
