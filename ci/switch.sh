# SPDX-License-Identifier: Apache-2.0
# Sourced only by stand.sh, holding the stand lock.
export GOTOOLCHAIN=local GOENV=off GOWORK=off GOPROXY=off CGO_ENABLED=0 GOAMD64=v1
export GOCACHE="$stand/go-cache"
go_root=$(mktemp -d "$work/goroot.XXXXXXXX")
trap 'rm -rf -- "$go_root"' EXIT
tar -C "$go_root" -xzf "$tools/go1.27.5.linux-amd64.tar.gz"
export GOROOT="$go_root/go" PATH="$go_root/go/bin:$PATH"
test "$(go env GOVERSION)" = go1.27.5
test -z "$(gofmt -l ci/report ci/catalog harness sim integration vm/preflight)"
go vet ./...
go test -trimpath -mod=readonly -count=1 ./ci/catalog
mkdir -p "$out/check"
cp -R model "$out/check/"
ln -s "$tools/tree/antt/lib" "$out/check/lib"
"$tools/tree/rattle/build/cargo/release/antt" report --no-cache --declared "$out/check/model" >"$out/model.json"
go run -mod=readonly -trimpath -buildvcs=false ./ci/report <"$out/model.json"

build "${reuse[@]}" //driver:driver
export RATTLER_DRIVER="$bin/driver/driver"
cmp "$RATTLER_DRIVER" "$RATTLER_DRIVER.verdict"
test ! -s "$RATTLER_DRIVER.verdict.axioms"
(cd "$bin" && sha256sum --strict -c "$root/ci/switch.sha256")
cp ci/switch.sha256 "$out/"
log="$out/false_switch.log"
if build //tests/false_switch:false_switch >"$log" 2>&1; then
    echo 'Accepted false port isolation postcondition' >&2
    exit 1
fi
grep -Fq 'Checking the theorem of //tests/false_switch:false_switch failed:' "$log"
grep -Fq 'i = 1, o = 2, hairpin = false, isolated = true, other = true' "$log"
grep -Eq '^[[:space:]]*goal returns, line [0-9]+ : ⟦result ≡ 1⟧ where result = if-path.value$' "$log"
grep -Fq '`known.path.result` = `std.Bool.false`' "$log"
grep -Fxq 'found 1 error' "$log"

go test -trimpath -mod=readonly -count=1 -v ./harness ./harness/bench ./sim | tee "$out/traces.log"
! grep -Eq '^[[:space:]]*--- SKIP:' "$out/traces.log" || exit 1
grep -Fq 'first seed 1, 1000 traces, 51000 individual transitions and snapshots' "$out/traces.log"
grep -Fq 'LLDP checked mandatory MAC TLVs, 24 truncations, 6144 byte cases, TTL and framing' "$out/traces.log"
grep -Fq 'LLDP neighbors checked expiry, refresh, withdrawal, 112 key bits, capacity and invalid snapshots' "$out/traces.log"
grep -Fq 'LACP v1 checked 110 truncations, two oversized payloads and 28160 single-byte cases' "$out/traces.log"
grep -Fq 'LACP flags checked 65536 Actor and Partner state pairs and three invalid requests' "$out/traces.log"
grep -Fq 'LACP partner checked 4096 combinations, 112 identity bits, 512 flag variations and four invalid requests' "$out/traces.log"
grep -Fq 'LACP recordPDU checked 262144 operational snapshots and four invalid requests' "$out/traces.log"
grep -Fq 'LACP Current checked 147456 transitions, ten invalid snapshots and two malformed requests' "$out/traces.log"
grep -Fq 'LACP Expired checked 393216 transitions, 18 invalid snapshots and three malformed requests' "$out/traces.log"
grep -Fq 'LACP Defaulted checked 32768 receive cycles, 28 invalid snapshots and three malformed requests' "$out/traces.log"
grep -Fq 'LACP PortDisabled checked 16384 samples, six chained events and five malformed requests' "$out/traces.log"
grep -Fq 'LACP PortDisabled recovery checked 12288 transitions, 16 rejections and three malformed requests' "$out/traces.log"
grep -Fq 'LACP updates checked 393216 state combinations, 224 identity bits, two chained arrivals and six invalid requests' "$out/traces.log"
grep -Fq 'LACP transmit checked 139264 transitions, 24576 invalid timers, nine chained steps and seven malformed requests' "$out/traces.log"
grep -Fq 'LACP selection checked 110592 inventories and port states, nine boundary cases and eight malformed requests' "$out/traces.log"
grep -Fq 'LACP Mux checked 49152 bound samples, cancellation, stale receipts, attempt exhaustion and ten malformed requests' "$out/traces.log"
grep -Fq 'LACP restore checked 40960 samples, link flap, early release, expiry and cancellation' "$out/traces.log"
grep -Fq 'LACP operation checked 262144 samples, direct entry, fallback, WTR and cancellation' "$out/traces.log"
grep -Fq 'LACP availability checked 131072 pairs, member loss, last loss, recovery and invalid inventories' "$out/traces.log"
grep -Fq 'LAG link checked 144 snapshots, VLAN isolation, loss, stale updates, FDB retention and flush' "$out/traces.log"
grep -Fq 'RSTP LAG checked partial loss, root loss, discard confirmation, stale reports and fresh Proposal' "$out/traces.log"
grep -Fq 'LAG recovery E2E checked Mux, failover, WTR, Proposal sync, phase confirmation, VLAN and FDB' "$out/traces.log"
grep -Fq 'RSTP checked all truncations, six byte sweeps and 1024 field vectors' "$out/traces.log"
grep -Fq 'RSTP checked all flag octets, five priority fields and wide path costs' "$out/traces.log"
grep -Fq 'RSTP root selection checked self, reflection, rejection, 255 ports and 512 generated snapshots' "$out/traces.log"
grep -Fq 'RSTP local roles checked all five roles, rejection, 255 ports and 512 generated snapshots' "$out/traces.log"
grep -Fq 'RSTP-ROLES checked 12 arrival orders, role and phase requests, stale rows and root loss' "$out/traces.log"
grep -Fq 'RSTP sync checked 8192 Proposal cases, stale roles, reflections and 255 ports' "$out/traces.log"
grep -Fq 'RSTP timers checked rounding, expiry, reselection, Proposal and 512 generated snapshots' "$out/traces.log"
grep -Fq 'RSTP-TIMERS checked 9 boundary cases and 5 chained arrivals including expiry and delayed recovery' "$out/traces.log"
grep -Fq 'RSTP transitions checked 40960 guard combinations, expiry, role changes and delay reload' "$out/traces.log"
grep -Fq 'RSTP TC checked 2560 combinations, entry, receipt, propagation and tcWhile expiry' "$out/traces.log"
grep -Fq 'RSTP targets checked 24576 source masks, quiet sources, reselection and 255 ports' "$out/traces.log"
grep -Fq 'RSTP LLC checked 65536 lengths, 15 byte sweeps and 512 padded and stripped pairs' "$out/traces.log"
grep -Fq 'RSTP compatibility checked 7 STP and version 3 captures across expiry and recovery' "$out/traces.log"
grep -Fq 'RSTP reception checked source and flag sweeps, expiry, Proposal and 1024 chained events' "$out/traces.log"
grep -Fq 'RSTP arrival checked expiry, full IDs, final path overflow, 255 ports and 512 snapshots' "$out/traces.log"
grep -Fq 'RSTP fresh Proposal checked ignored captures, new roles, 256 flag cases and 255 ports' "$out/traces.log"
grep -Fq 'RSTP pending Proposal checked discard, cancellation, 42 interval pairs and 256 polls' "$out/traces.log"
grep -Fq 'RSTP Agreement checked early and repeated takes, Root, Alternate and final election' "$out/traces.log"
grep -Fq 'RSTP Agreement frame checked Root, Alternate, self, age rounding, TC and rejection' "$out/traces.log"
grep -Fq 'RSTP transmit checked hold limits, Hello expiry, target accounting and deferred plans' "$out/traces.log"
grep -Fq 'RSTP wait checked periodic Hello, budget, cancellation, retries and 256 steps' "$out/traces.log"
grep -Fq 'RSTP exchange checked mixed samples, final Root flags, cancellation and 256 steps' "$out/traces.log"
grep -Fq 'RSTP-HANDSHAKE checked shared reception, delayed discard, loss and late replies' "$out/traces.log"
grep -Fq 'RSTP receipt checked Root and Alternate replies, flag sweeps, role changes, stale epochs and 256 events' "$out/traces.log"
grep -Fq 'RSTP Agreement step checked 1536 guard cases, stale epochs, expiry and reelection' "$out/traces.log"
grep -Fq 'RSTP confirmation checked 1920 report cases, expiry, cancellation, replay and 256 samples' "$out/traces.log"
grep -Fq 'RSTP confirmed TC checked 1024 two-port traces, stale reports, expiry and 256 samples' "$out/traces.log"
grep -Fq 'RSTP confirmed targets checked 3072 masks, mixed stamps, replay, expiry and 255 ports' "$out/traces.log"
grep -Fq 'RSTP propagation checked 3072 masks, 192 timer cases, no echo and 255 ports' "$out/traces.log"
grep -Fq 'RSTP flush map checked reconfiguration, malformed bindings, replay, live timers and 255 ports' "$out/traces.log"
grep -Fq 'RSTP flush commands checked 255 ports, exact fit, exhaustion, stale generations and replay' "$out/traces.log"
grep -Fq 'RSTP flush effect checked two VLANs, MAC moves, relearning and replay across generations' "$out/traces.log"
grep -Fq 'RSTP static forest checked 1024 simple graphs, 729 multigraphs, reordered links and 4096 wires' "$out/traces.log"
grep -Fq 'Staged flush checked 12 undelivered commands, 12 lost replies and 72 rejected replays' "$out/traces.log"
grep -Fq 'Staged unicast checked 144 paths via B, 360 stale stops and 72 bidirectional recoveries' "$out/traces.log"
grep -Fq 'Staged relay checked 1512 tagged broadcasts and 2160 host deliveries on VLANs 10 and 4094' "$out/traces.log"
grep -Fq 'Staged E2E checked 3 bridge processes, 36 dispatch orders and 144 partial rounds' "$out/traces.log"
grep -Fq 'Completion checked 128 plans, full target reports, stale counters and final sequence' "$out/traces.log"
grep -Fq 'All VLANs checked 128 triangle plans, remote-only VID 4094, parallel cables and mixed tagging' "$out/traces.log"
grep -Fq 'Staged changes checked 4096 triangle plans, exact blocking confirmations, stale reports and sequence exhaustion' "$out/traces.log"
grep -Fq 'Port transition checked 4096 pairs of snapshots and 64 endpoint choices each' "$out/traces.log"
grep -Fq 'Port graph checked 576 endpoint pairs, VLANs, parallel links, stale snapshots and ambiguous wiring' "$out/traces.log"
grep -Fq 'Ethernet checked 122 tagged and untagged captures' "$out/traces.log"
grep -Fq 'VLAN checked 243 captures on access and trunks with and without PVID' "$out/traces.log"
grep -Fq 'FDB checked 28 events across capacity, expiry and generation changes' "$out/traces.log"
grep -Fq 'Strict IPv4 ACL checked 12 ingress and egress cases including UDP options and Ethernet padding' "$out/traces.log"
for name in BenchmarkKeys DriverStream StagedBridges Differential Wire EthernetAudit VLANAudit FDBAudit ManagementAndFDB FDBCollisions FlushPort ACL UDPOptionsAudit Topology; do
    grep -q "^--- PASS: Test$name (" "$out/traces.log"
done

# Restore the exact test image from its registered inputs. A fresh independent
# checkout can reproduce it once using the command in integration/EVIDENCE.md.
sha256sum -c --strict ci/guest-inputs.sha256
printf '%s  %s\n' b517582fa7d5a65dd66ffb6477f3d097a8b8de3f9fbea1bb1d217123205ddd5d "${GUEST_TEST:?}" | sha256sum --strict -c -
vm/run.sh "${VM_CACHE:?}" vm/debian.lock "$EXPECTED_SHA" "$GUEST_TEST" "$RATTLER_DRIVER" TestLinuxBridge | tee "$out/guest.log"
grep -Fq 'compared 31 frames, one port flush, 10 dynamic entries' "$out/guest.log"
grep -Fxq "RATTLER_VM_RESULT commit=$EXPECTED_SHA test=TestLinuxBridge status=PASS exit=0" "$out/guest.log"
(cd "$bin" && sha256sum --strict --quiet -c "$out/switch.sha256")
(cd "$out" && sha256sum model.json traces.log guest.log false_range.log false_switch.log proofs.sha256 switch.sha256 > results.sha256)
