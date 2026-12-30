#!/bin/bash
# Offline only. QEMU receives no network device.
set -euo pipefail
here=$(dirname -- "$(realpath -e -- "$0")")
source "$here/packages.sh"
[[ $# == 6 ]] || die "usage: $0 WORK LOCK COMMIT INTEGRATION.TEST RATTLER_DRIVER TEST_NAME"
workspace "$1"
commit=$3
test_name=$6
[[ $commit =~ ^[a-f0-9]{40}$ && $test_name =~ ^Test[A-Za-z0-9_]+$ ]] || die "need full commit and one top-level Go test"
[[ -f $4 && -f $5 ]] || die "missing binary"
cp -- "$2" "$tmp/lock"
hostroot="$tmp/host"
guestroot="$tmp/guest"
image="$tmp/image"
mkdir -p "$hostroot" "$guestroot" "$image"/{dev,proc,sys,tmp,etc,usr/bin,usr/lib,usr/lib64,usr/sbin}

extract_deb() {
    local path=$1 sha=$2 group=$4
    verify_deb "$path" "$sha"
    dpkg-deb --extract "$path" "$tmp/$group"
}
read_lock "$tmp/lock" extract_deb

# Use the private loader to avoid setting LD_LIBRARY_PATH on the host shell.
lib=usr/lib/x86_64-linux-gnu
runtime() {
    local root=$1 name=$2
    shift 2
    env -i PATH=/usr/bin:/bin HOME="$tmp" LC_ALL=C TMPDIR="$tmp" \
        QEMU_MODULE_DIR="$root/$lib/qemu" \
        "$root/$lib/ld-linux-x86-64.so.2" --inhibit-cache --library-path "$root/$lib" --argv0 "$name" "$@"
}

kernels=("$guestroot"/boot/vmlinuz-*)
[[ ${#kernels[@]} == 1 && -f ${kernels[0]} ]] || die "expected one Debian kernel"
kernel=${kernels[0]}
kver=${kernel##*/vmlinuz-}
modules=usr/lib/modules/$kver
[[ -d $guestroot/$modules ]] || die "kernel modules missing"
# An empty dpkg database may omit base-files, which supplies merged-/usr links.
if [[ ! -e $guestroot/lib ]]; then ln -s usr/lib "$guestroot/lib"; fi
for dir in bin sbin lib lib64; do
    ln -s "usr/$dir" "$image/$dir"
done
for command in busybox ip bridge kmod; do
    for path in "$guestroot"/usr/{bin,sbin}/"$command"; do
        if [[ -f $path && ! -L $path ]]; then
            install -m 755 "$path" "$image/usr/bin/$command"
            break
        fi
    done
    [[ -x $image/usr/bin/$command ]] || die "missing $command"
done
ln -s kmod "$image/usr/bin/modprobe"
ln -s ../bin/kmod "$image/usr/sbin/modprobe"
mkdir -p "$image/$lib"
cp -a -- "$guestroot/$lib"/*.so* "$image/$lib/"
ln -s /lib/x86_64-linux-gnu/ld-linux-x86-64.so.2 "$image/usr/lib64/ld-linux-x86-64.so.2"

# Resolve transitive module dependencies against the selected kernel. Do not
# consult the running kernel's module tree or install/load anything on the host.
mkdir -p "$tmp/empty" "$image/$modules"
kmod="$guestroot/usr/bin/kmod"
runtime "$guestroot" depmod "$kmod" -C "$tmp/empty" -b "$guestroot" "$kver"
cp -- "$guestroot/$modules"/modules.* "$image/$modules/"
for module in tun veth bridge af_packet; do
    runtime "$guestroot" modprobe "$kmod" -C "$tmp/empty" -d "$guestroot" -S "$kver" \
        --show-depends "$module" > "$tmp/deps"
    while read -r op path rest; do
        case $op in
            builtin) continue ;;
            insmod) path=$(realpath -e -- "$path") ;;
            *) die "unexpected module dependency $op" ;;
        esac
        [[ $path == "$guestroot/$modules/"* ]] || die "unexpected module path"
        install -D -m 644 "$path" "$image/${path#"$guestroot/"}"
    done < "$tmp/deps"
done

nonce=${tmp##*.}
printf '%s %s %s\n' "$commit" "$test_name" "$nonce" > "$image/vm.args"
install -m 755 "$here/init" "$image/init"
install -m 755 "$4" "$image/usr/bin/integration.test"
install -m 755 "$5" "$image/usr/bin/rattler"
sha256sum "$tmp/lock" "$image"/usr/bin/{integration.test,rattler}
(
    cd "$image"
    find . -print0 | sort -z | runtime "$hostroot" cpio "$hostroot/usr/bin/cpio" \
        --null --create --format=newc --owner=0:0 --quiet
) | gzip -1 > "$tmp/initramfs.gz"

# No disks or shared paths, no host NICs, no monitor and no KVM. Bound both
# guest time and wall time. Require a clean QEMU exit before accepting output.
qemu="$hostroot/usr/bin/qemu-system-x86_64"
(
    ulimit -f 32768
    timeout --kill-after=5s 300s env -i PATH=/usr/bin:/bin HOME="$tmp" LC_ALL=C TMPDIR="$tmp" \
        QEMU_MODULE_DIR="$hostroot/$lib/qemu" \
        "$hostroot/$lib/ld-linux-x86-64.so.2" --inhibit-cache --library-path "$hostroot/$lib" "$qemu" \
        -L "$hostroot/usr/share/qemu" -bios "$hostroot/usr/share/seabios/bios-256k.bin" \
        -machine pc,accel=tcg -cpu max -smp 2 -m 1024 -nic none -nodefaults -no-user-config \
        -display none -monitor none -serial stdio -no-reboot \
        -sandbox on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny \
        -kernel "$kernel" -initrd "$tmp/initramfs.gz" \
        -append "console=ttyS0,115200 rdinit=/init panic=1 quiet" </dev/null | tee "$tmp/console"
)
tr -d '\r' < "$tmp/console" > "$tmp/results"
expected="RATTLER_VM_GUEST commit=$commit test=$test_name nonce=$nonce status=PASS exit=0"
[[ $(grep -c '^RATTLER_VM_GUEST ' "$tmp/results") == 1 ]] || die "missing or duplicate guest result"
grep -Fxq "$expected" "$tmp/results" || die "guest test failed"
printf 'RATTLER_VM_RESULT commit=%s test=%s status=PASS exit=0\n' "$commit" "$test_name"
