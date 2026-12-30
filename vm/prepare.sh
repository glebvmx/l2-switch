#!/bin/bash
# Resolve ONCE for a new reviewed pin set. Restore from that lock on other hosts.
set -euo pipefail
here=$(dirname -- "$(realpath -e -- "$0")")
source "$here/packages.sh"
[[ $# == 3 ]] || die "usage: $0 resolve|fetch|check WORK LOCK"
workspace "$2"
lock=$(realpath -m -- "$3")

# Keep the user's apt configuration, hooks, package lists, dpkg state, logs and
# archives separate from this download. Trust the system Debian archive keyring.
apt_setup() {
    local key=/usr/share/keyrings/debian-archive-keyring.gpg
    [[ -r $key ]] || die "Debian archive keyring required"
    mkdir -p "$tmp"/{lists/partial,log,cache/archives/partial,empty}
    : > "$tmp/status"
    cat > "$tmp/sources.list" <<SOURCES
deb [arch=amd64 signed-by=$key] https://deb.debian.org/debian trixie main
deb [arch=amd64 signed-by=$key] https://deb.debian.org/debian trixie-updates main
deb [arch=amd64 signed-by=$key] https://deb.debian.org/debian-security trixie-security main
SOURCES
    export APT_CONFIG="$tmp/apt.conf"
    cat > "$APT_CONFIG" <<APT
Dir::Etc "$tmp";
Dir::Etc::parts "$tmp/empty";
Dir::Etc::main "$tmp/empty/unused";
Dir::Etc::sourcelist "$tmp/sources.list";
Dir::Etc::sourceparts "$tmp/empty";
Dir::Etc::preferencesparts "$tmp/empty";
Dir::State "$tmp";
Dir::State::status "$tmp/status";
Dir::State::lists "$tmp/lists";
Dir::Log "$tmp/log";
Dir::Cache "$tmp/cache";
APT::Architecture "amd64";
Acquire::Languages "none";
Acquire::AllowInsecureRepositories "false";
Acquire::Check-Valid-Until "true";
APT::Get::AllowUnauthenticated "false";
APT::Update::Error-Mode "any";
APT
}

resolve_group() {
    local group=$1 archive="$tmp/$1" uri name unused pkg path sha fields
    shift
    mkdir -p "$archive/partial"
    local plan=(apt-get -o "Dir::Cache::archives=$archive" -y --no-install-recommends --download-only)
    # Read the URL plan from the same authenticated indices used for download.
    "${plan[@]}" --print-uris install "$@" > "$tmp/plan"
    declare -A urls=()
    while read -r uri name unused; do
        [[ $uri == \'*\' ]] || continue
        uri=${uri:1:-1}
        valid_url "$uri" || die "unexpected APT source $uri"
        urls["$name"]=$uri
    done < "$tmp/plan"
    "${plan[@]}" install "$@"
    for pkg in "$archive"/*.deb; do
        [[ -f $pkg ]] || die "APT downloaded no archives for $group"
        name=${pkg##*/}
        uri=${urls[$name]:-}
        [[ -n $uri ]] || die "unplanned package $name"
        sha=$(sha256sum "$pkg")
        sha=${sha%% *}
        path="$work/debs/$sha.deb"
        fields=$(dpkg-deb --show --showformat='${Package}\t${Version}\t${Architecture}' "$pkg")
        printf '%s\t%s\t%s\t%s\n' "$group" "$fields" "$sha" "$uri" >> "$tmp/rows"
        if [[ -e $path ]]; then
            verify_deb "$path" "$sha"
        else
            mv -T -- "$pkg" "$path"
        fi
    done
}

fetch_deb() {
    local path=$1 sha=$2 url=$3
    if [[ ! -e $path ]]; then
        /usr/lib/apt/apt-helper download-file "$url" "$tmp/$sha.deb" "SHA256:$sha"
        verify_deb "$tmp/$sha.deb" "$sha"
        mv -T -- "$tmp/$sha.deb" "$path"
    fi
    verify_deb "$path" "$sha"
}

case $1 in
    resolve)
        [[ ! -e $lock ]] || die "lock already exists"
        apt_setup
        apt-get update
        resolve_group host qemu-system-x86 seabios cpio
        resolve_group guest linux-image-amd64 iproute2 kmod busybox-static
        sort "$tmp/rows" > "$tmp/lock"
        read_lock "$tmp/lock" verify_deb
        (set -C; cat "$tmp/lock" > "$lock")
        ;;
    fetch)
        apt_setup
        read_lock "$lock" fetch_deb
        ;;
    check)
        read_lock "$lock" verify_deb
        ;;
    *) die "use resolve, fetch or check" ;;
esac
sha256sum "$lock"
