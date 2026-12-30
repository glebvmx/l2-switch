#!/bin/bash
# Source only from prepare.sh and run.sh. Nothing is installed in the host.
set -euo pipefail
umask 077
export LC_ALL=C
die() { printf 'vm: %s\n' "$*" >&2; exit 1; }
(( EUID != 0 )) || die "run as an ordinary user"
[[ $(dpkg --print-architecture) == amd64 ]] || die "Debian amd64 required"

workspace() {
    mkdir -p -- "$1"
    work=$(realpath -e -- "$1")
    [[ $work =~ ^/[a-zA-Z0-9_./+-]+$ && -O $work ]] || die "use a private workspace without spaces"
    tmp=$(mktemp -d -- "$work/tmp.XXXXXXXX")
    trap 'rm -rf -- "$tmp"' EXIT
    export TMPDIR="$tmp"
    mkdir -p -- "$work/debs"
    [[ -O $work/debs && ! -L $work/debs ]] || die "invalid cache directory"
}

valid_url() {
    [[ $1 =~ ^https://deb\.debian\.org/(debian/pool|debian-security/pool/updates)/main/[a-zA-Z0-9+._%~/-]+\.deb$ && $1 != *..* ]]
}

# A lock row is a component, package, version, architecture, SHA-256, URL.
# Supply a trusted lock from the project revision under test.
read_lock() {
    local lock=$1 callback=$2 group package version arch sha url extra
    local host=0 guest=0
    [[ -s $lock ]] || die "empty or missing lock"
    while read -r group package version arch sha url extra || [[ -n $group ]]; do
        case $group in
            host) host=1 ;;
            guest) guest=1 ;;
            *) die "invalid package group" ;;
        esac
        [[ -z $extra && $sha =~ ^[a-f0-9]{64}$ && $package =~ ^[a-z0-9.+-]+$ &&
           ( $arch == amd64 || $arch == all ) ]] || die "invalid lock row"
        valid_url "$url" || die "invalid Debian URL for $package"
        "$callback" "$work/debs/$sha.deb" "$sha" "$url" "$group" "$package" "$version" "$arch" </dev/null
    done < "$lock"
    (( host && guest )) || die "lock must include host and guest packages"
}

verify_deb() {
    local path=$1 sha=$2
    [[ -f $path && ! -L $path ]] || die "missing pinned archive $sha"
    printf '%s  %s\n' "$sha" "$path" | sha256sum --check --status || die "wrong SHA-256 for $sha"
}
