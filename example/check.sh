#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Run this client outside the checkout. The switch supplies only source files.
set -euo pipefail
umask 077
export GIT_OPTIONAL_LOCKS=0
here=$(dirname "$(realpath -e "$0")")
src=$(realpath -e "${1:?pass the switch checkout}")
stand=$(realpath -e "${STAND:?set STAND to the prepared offline stand}")
work="$stand/external-check"
tools="$stand/toolchain"
bin="$work/output/execroot/_main/bazel-out/k8-fastbuild/bin"
[[ "$work/" != "$src/"* ]]
exec 9>"$stand/switch.lock"
flock -w 180 9
check_source() {
    test "$(git -C "$src" rev-parse HEAD)" = "${EXPECTED_SHA:?set EXPECTED_SHA to the switch commit}"
    test -z "$(git -C "$src" status --porcelain --ignored)"
    (cd "$stand" && sha256sum --strict -c "$src/ci/inputs.sha256")
}
check_source
test ! -e "$work/verified"
test ! -e "$bin/smoke.verdict"
mkdir -p "$work/client"
if [[ ! -L "$work/switch" ]]; then ln -s "$src" "$work/switch"; fi
test "$(realpath -e "$work/switch")" = "$src"
cd "$work/client"
cp -R "$here"/{BUILD.bazel,MODULE.bazel,src,proofs} .
cp "$src"/{.bazelrc,.bazelversion,MODULE.bazel.lock} .
sha256sum BUILD.bazel MODULE.bazel MODULE.bazel.lock .bazelrc .bazelversion src/main.rt proofs/Lib.antt > "$work/client.sha256"
nice -n 15 "$tools/bazel" --nosystem_rc --nohome_rc \
    --host_jvm_args=-XX:ActiveProcessorCount=4 \
    --output_user_root="$work/user" --output_base="$work/output" build \
    --override_module="rattle=$tools/tree/rattle" --define checked=off \
    --distdir="$stand/verify/dist" --repository_cache="$stand/verify/cache" \
    --repository_disable_download --lockfile_mode=error --symlink_prefix=/ \
    --color=no --curses=no --jobs=1 --show_progress_rate_limit=30 //:smoke 9>&- 2>&1 | tee "$work/build.log"
sha256sum --strict -c "$work/client.sha256"
check_source
cd "$bin"
cmp external/rattle+/rattle "$tools/tree/rattle/build/rattle"
test -s smoke.theorem
test -s smoke.verdict
cmp smoke smoke.verdict
test ! -s smoke.verdict.axioms
sha256sum smoke smoke.theorem smoke.verdict external/rattler_switch+/bridge/bridge.theorem > "$work/proofs.sha256"
./smoke
sha256sum --strict -c "$work/proofs.sha256"
printf '%s smoke exit=0\n' "$EXPECTED_SHA" | tee "$work/verified"
