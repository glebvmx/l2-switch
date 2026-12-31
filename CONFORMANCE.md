# Switch conformance audit

This is the switch side of the [network-specs audit][catalog]. Its [RSTP profile][profile] supplies test questions. The [register][register] has three open requirements. An AnTT result establishes a model property under its assumptions. Agreement with a Go oracle checks the executable on the supplied inputs. Neither result settles the source review.

## Evidence

Track four fields independently for each row. `source_review` stays **open** until the published clause, applicable amendments, exceptions and units have been checked. The other columns name the `implementation`, `proof` and `test` symbols. A dash indicates missing evidence. Never infer a pass for an entire protocol from a row.

The [baseline][base] is commit `3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f`. The links below pin its model, checked theorems and existing test sources. [Portable CI][ci] checks the tree and unit tests. The linked driver and differential tests run separately under [stand CI][stand]. The baseline's verified `results.sha256` digest is `faa0baa843dfe46d5059ab8eaf977fcc1c173ee6679d48219c428af1c8636057`. See the [reproduction procedure](evidence/README.md). New scenarios are listed separately from baseline evidence.

## RSTP-TIMERS

Source review is open for **every row**. Trace the historical [timer rules](DESIGN.md#port-timers) to [802.1Q-2022][q] and assess Qcj, Qcw, Qcz, Qdj, Qdx and Qdy individually. Separate management attributes from transition rules. The controller supplies elapsed whole seconds. The bridge FDB has its own clock.

| Behavior | Implementation in [rstp][rt] | AnTT proof | Go comparison |
|---|---|---|---|
| Round age, apply Max Age and clamp Hello | `info_lifetime` | [Timers][timers] `lifetime`, `interval` | [checkTimers][clock-test] |
| Decrement eight durations by 256 units per second, saturating at zero | `tick` | [Timers][timers] `countdown`, `tick-add` | [checkTimers][clock-test] |
| Remove expired information before election | `advance_time` | [Timers][timers] `expiry`, `reelect` | [checkTimers][clock-test] |
| Reload only rcvd_info_while on accepted receipt | `receive_info` | [Reception][rx] `expired`, `live`, `updated`, `ignored` | [checkReception][rx-test] |
| Advance each port once and elect after arrival | `receive_frame` | [Arrival][arrival] `once`, `elected` | [checkArrival][arrival-test] |
| Reload hello_when on periodic service | `wait_agreement` | [Wait][wait] `reload`, `skip` | [checkWait][wait-test] |
| Decrement tx_count by one per second, enforce hold limit and charge one successful transmission | `tick`, `release_agreement` | [Timers][timers] `tick-add`, [Transmit][tx] `deferred`, `accounting` | [checkTimers][clock-test], [checkAgreementFrame][tx-test] |
| Apply fd_while only on matching phase confirmation | `confirm_phase` | [Confirmation][confirm] `delay`, `unchanged` | [checkConfirmation][confirm-test] |
| Start or preserve tc_while on an active port | `tc_step` | [TopologyChange][tc] `reload`, `running` | [checkTopologyChange][tc-test] |

The countdown row includes rr_while, rb_while, mdelay_while and edge_delay_while. The model reads the first two during port transitions. The controller supplies all four initial values. Their start and reset rules remain open.

### Reproduce the boundary trace

[checkTimerAudit](harness/timer_audit_test.go) drives opcode 19 in `TestDriverStream`. One enabled port sees a superior Designated BPDU. Hello is 512 units. After one second, the same valid BPDU reloads the lifetime to 1536 and selects Root. A truncated 52-byte capture behaves like silence.

| Initial rcvd_info_while | Silence or truncation | Same valid BPDU |
|---|---|---|
| 255 | 0, Designated | Recorded |
| 256 | 0, Designated | Recorded |
| 257 | 1, Root | Repeated |

The chained case records at second 0, refreshes at 5 and observes one second left at 10. A truncated capture at 11 coincides with expiry and the first loss of Root. A delayed copy at 12 restores Root. Each comparison includes the action, full priority vector, role, stored information, all clocks and the unchanged bridge header.

## Remaining checks

| Area | Existing boundary | Next check |
|---|---|---|
| RSTP-ROLES | [Snapshot election](PROOFS.md#rstp-local-roles) | Replay competing arrivals in both orders, break ties and disable the winner |
| RSTP-HANDSHAKE | [Point-to-point exchange](PROOFS.md#agreement-exchange) | Delay discard, lose a reply and recheck role, epoch and link type |
| Ethernet, VLAN and FDB | [Ethernet II without FCS](DESIGN.md#data-path), one tag, dynamic learning | Check [802.3-2022][ethernet], [802.1Q-2022][q], RFC 894 and 9542 against the capture point, tag policy, filtering and ageing |
| STP and MSTP | [RST BPDU profile](DESIGN.md#rst-bpdu-profile) | Separate classic interoperability from multiple spanning trees |
| LACP | [Receive snapshots](PROOFS.md#lacp-expired-recovery-and-defaults) based on a draft | Check [802.1AX-2020][ax] and AXdz, then Defaulted recovery, selection, Mux and link loss |
| Other L2 profiles | Stacked tags rejected, ordinary multicast flooded subject to port policy | QinQ, LLDP, IGMP and MLD snooping, 802.1X |
| IP and transport | [Delegated IPv4 ACL](policy/src/lib.rt) | Separate strict length checks, UDP options and Ethernet padding. Check IPv6 transparency |
| Measurement and management | [Driver benchmarks](benchmarks/index.md) and a test stream | Compare RFC 2544 and 2889 methodology and classify management dependencies |

For a discrepancy record the source and clause, smallest input trace, expected and actual results, first divergent event and affected SHA. Keep the case open until a regression test and the corresponding proof cover the correction.

[catalog]: https://github.com/glebvmx/network-specs/tree/f6e99fe8e9e08a558b3f3fe3c9501f1ebd4ba1d2
[profile]: https://github.com/glebvmx/network-specs/blob/f6e99fe8e9e08a558b3f3fe3c9501f1ebd4ba1d2/profiles/l2/rstp.md
[register]: https://github.com/glebvmx/network-specs/blob/f6e99fe8e9e08a558b3f3fe3c9501f1ebd4ba1d2/requirements/rstp.json
[q]: https://standards.ieee.org/ieee/802.1Q/10323/
[ethernet]: https://standards.ieee.org/ieee/802/10422/
[ax]: https://standards.ieee.org/ieee/802.1AX/6768/
[base]: https://github.com/glebvmx/rattler-switch/tree/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f
[ci]: https://github.com/glebvmx/rattler-switch/actions/runs/52999039164
[stand]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/ci/stand.sh
[rt]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/src/lib.rt
[timers]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Timers.antt
[rx]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Reception.antt
[arrival]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Arrival.antt
[wait]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Wait.antt
[tx]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Transmit.antt
[confirm]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Confirmation.antt
[tc]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/TopologyChange.antt
[clock-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/timers_test.go
[rx-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/reception_test.go
[arrival-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/arrival_test.go
[wait-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/wait_test.go
[tx-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/agreement_frame_test.go
[confirm-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/confirmation_test.go
[tc-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/topology_change_test.go
