# SPDX-License-Identifier: Apache-2.0
# Sourced from stand.sh with an exclusive lock and verified compiler.
tools=$stand/toolchain
work=$stand/verify
bin=$work/output/execroot/_main/bazel-out/k8-fastbuild/bin
build() {
    nice -n 15 "$tools/bazel" --nosystem_rc --nohome_rc \
        --host_jvm_args=-XX:ActiveProcessorCount=4 \
        --output_user_root="$work/user" --output_base="$work/output" build \
        --override_module="rattle=$tools/tree/rattle" --define checked=off \
        --distdir="$work/dist" --repository_cache="$work/cache" \
        --repository_disable_download --lockfile_mode=error --symlink_prefix=/ \
        --color=no --curses=no --jobs=1 --show_progress_rate_limit=30 "$@" 9>&-
}
