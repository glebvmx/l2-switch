# Switch conformance audit

This is the switch side of the [network-specs audit][catalog]. Its [RSTP profile][profile] supplies test questions. The [register][register] has three open requirements. An AnTT result establishes a model property under its assumptions. Agreement with a Go oracle checks the executable on the supplied inputs. Neither result settles the source review.

## Evidence

Track four fields independently for each row. `source_review` stays **open** until the published clause, applicable amendments, exceptions and units have been checked. The other columns name the `implementation`, `proof` and `test` symbols. A dash indicates missing evidence. Never infer a pass for an entire protocol from a row.

The [baseline][base] is commit `3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f`. The links below pin its model, checked theorems and existing test sources. [Portable CI][ci] checks the tree and unit tests. The linked driver and differential tests run separately under [stand CI][stand]. The baseline's verified `results.sha256` digest is `faa0baa843dfe46d5059ab8eaf977fcc1c173ee6679d48219c428af1c8636057`. See the [reproduction procedure](evidence/README.md). A replay with a separate revision lists its own evidence below.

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
| Decrement tx_count by one per second, enforce hold limit and charge one successful transmission | `tick`, `release_agreement` | [tick][tick] and [Timers][timers] `tick-add`, [Transmit][tx] `deferred`, `accounting` | [checkTimers][clock-test], [checkAgreementFrame][tx-test] |
| Apply fd_while only on matching phase confirmation | `confirm_phase` | [Confirmation][confirm] `accepted`, `delay`, `unchanged` | [checkConfirmation][confirm-test] |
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

Verified [test source](https://github.com/glebvmx/rattler-switch/blob/12e938ecdb4fb9e6aa6e1b3551722bc5839e8764/harness/timer_audit_test.go) at `12e938ecdb4fb9e6aa6e1b3551722bc5839e8764` with [portable CI](https://github.com/glebvmx/rattler-switch/actions/runs/53002282774). The separate stand run has `results.sha256` digest `693ca40d367edd04adb89a52c25250e3a8a957b785acf5ae30b537edf43154b9`.

## RSTP-ROLES

Source review against [802.1Q-2022][q] remains open. The [historical role rules](DESIGN.md#local-port-roles) describe the current profile. The following symbols share the baseline above.

| Behavior | Implementation in [rstp][rt] | AnTT proof | Go comparison |
|---|---|---|---|
| Minimize the full priority vector | `select_root` | [RootChoice][choice] `selected`, `root-port` | [checkRoots][root-test] |
| Assign a role to each port, including disabled ports | `select_roles` | [Roles][roles] `snapshot`, `disabled`, `root-role` | [checkRoles][roles-test] |
| Elect on the complete snapshot after each capture | `receive_frame` | [Arrival][arrival] `once`, `elected` | [checkArrival][arrival-test] |
| Block forwarding on a stale role observation | `port_step` | [Transitions][transitions] `discard`, `forwarding` | [checkTransitions][transition-test] |

[checkRoleAudit](harness/role_audit_test.go) delivers two advertisements for one root in both orders. Port numbers stay sorted throughout. The six pairs of runs vary path costs in both directions, then hold costs equal to test sender Bridge ID, sender Port ID and local port priority. The test compares both final snapshots byte for byte, rejects disabling the winner with stale information and checks failover after its record is removed. Phase probes after each event supply the previous roles with forwarding set. They check controller requests only. The test does not apply them to a bridge.

Verified [test source](https://github.com/glebvmx/rattler-switch/blob/278c69e3576010b682dc82da77f83d3472b5cf48/harness/role_audit_test.go) at `278c69e3576010b682dc82da77f83d3472b5cf48` with [portable CI](https://github.com/glebvmx/rattler-switch/actions/runs/53002837821). The separate stand run has `results.sha256` digest `e945cd6ac7eaf65af98e68a63ee59ae18b5acea86e94e0543082be8d87a954ba`.

## RSTP-HANDSHAKE

Source review against [802.1Q-2022][q] remains open. The [point-to-point profile](DESIGN.md#agreement-exchange) now has an explicit link check. The following links use the [driver source revision][link-source] `e0e0a0ef581911824323c64d18606836e0448989`.

| Behavior | Implementation in [rstp][link-rt] | AnTT proof | Go comparison |
|---|---|---|---|
| Keep reception and election but suppress Agreement on shared links | `begin_link_exchange` | [ExchangeTrace][exchange] `link-start`, `shared-link` | [checkWait][link-test] |
| Wait for discard, issue once from the final sample | `step_exchange`, `release_exchange` | [ExchangeTrace][exchange] `sequence`, `release`, `closed` | [checkWait][link-test] |
| Preserve a matching offer on loss, cancel it on role change and reject stale captures | `receive_agreement` | [Receipt][receipt] `survivor`, `changed`, `stale`, `once` | [checkReceipt][receipt-test] |
| Gate rapid transition on the current election and link mode | `agreement_step` | [AgreementStepProof][step] `cancelled`, `accelerated` | [checkAgreementStep][step-test] |

The responder receives a Proposal while a second port is learning and forwarding. The harness checks the discard mask and absence of an early frame, then supplies the quiet observation one second later. It passes the resulting 60-byte reply to the proposer. A missing capture followed by a role or medium change closes the offer even if the old reply arrives after restoration. The shared-link run uses the same initial BPDU and checks both release attempts. The controller owns observations, link changes and capture epochs.

## Remaining checks

| Area | Existing boundary | Next check |
|---|---|---|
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
[tick]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Lib.antt#L275
[choice]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/RootChoice.antt
[roles]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Roles.antt
[transitions]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/rstp/specs/Transitions.antt
[root-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/root_test.go
[roles-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/roles_test.go
[transition-test]: https://github.com/glebvmx/rattler-switch/blob/3d0cd1fcfbb8d8427aa1a23e2fe239c15e1f5c5f/harness/transitions_test.go
[link-source]: https://github.com/glebvmx/rattler-switch/tree/e0e0a0ef581911824323c64d18606836e0448989
[link-rt]: https://github.com/glebvmx/rattler-switch/blob/e0e0a0ef581911824323c64d18606836e0448989/rstp/src/lib.rt
[exchange]: https://github.com/glebvmx/rattler-switch/blob/e0e0a0ef581911824323c64d18606836e0448989/rstp/specs/ExchangeTrace.antt
[receipt]: https://github.com/glebvmx/rattler-switch/blob/e0e0a0ef581911824323c64d18606836e0448989/rstp/specs/Receipt.antt
[step]: https://github.com/glebvmx/rattler-switch/blob/e0e0a0ef581911824323c64d18606836e0448989/rstp/specs/AgreementStepProof.antt
[link-test]: https://github.com/glebvmx/rattler-switch/blob/e0e0a0ef581911824323c64d18606836e0448989/harness/wait_test.go
[receipt-test]: https://github.com/glebvmx/rattler-switch/blob/e0e0a0ef581911824323c64d18606836e0448989/harness/receipt_test.go
[step-test]: https://github.com/glebvmx/rattler-switch/blob/e0e0a0ef581911824323c64d18606836e0448989/harness/agreement_step_test.go
