# Test stream

One process owns one bridge, starting at `init()`. The caller sends a request on
stdin and reads one reply on stdout before sending the next request. All integers
are unsigned and big endian. Both directions use a four-byte body length followed
by that many bytes. The length excludes its own four bytes and cannot exceed
4 MiB. EOF between records terminates cleanly. A partial record, oversized body
or failed I/O terminates the process with status 2. Do not retry an event after
losing its reply. The transition may already have run.

In the tables, a suffix gives a field's width in bytes. A flag occupies one byte,
either 0 or 1. An optional field is a presence flag followed by the field only
when present. Each list starts with its two-byte count. For each ACL list only,
65535 means absent and zero means attached but empty.

## Requests

| Opcode (one byte) | Fields in wire order | Operation |
|---|---|---|
| 0 | none | Reset to the initial state |
| 1 | expected generation 8, capacity 4, TTL 8, list of ports | Apply configuration |
| 2 | tick 8 | Advance time |
| 3 | generation 8, sequence 8, list of links | Apply an STP snapshot |
| 4 | ingress 2, length 2, Ethernet bytes | Receive |
| 5 | none | Read the FDB |
| 6 | count 4, ingress 2, length 2, Ethernet bytes | Replay the receive event 1–1,000,000 times |
| 7 | generation 8, sequence 8, port ID 2 | Flush the port's dynamic FDB entries in every VLAN |
| 8 | length 2, RST BPDU bytes | Inspect a version 2 payload without changing the bridge |
| 9 | advertisement A, advertisement B | Compare message and root path priorities without changing the bridge |
| 10 | bridge ID 8, list of advertisements | Select a root from stored received information |
| 11 | bridge ID 8, list of (enabled flag, advertisement) | Select local roles from a full port snapshot |
| 12 | fields of opcode 11, target port ID 2, list of observations | Check one Proposal round |
| 13 | bridge ID 8, elapsed seconds 4, list of (enabled flag, advertisement, timers) | Expire messages and select roles |
| 14 | fields of opcode 13, observation, delay 2, sync flag, disputed flag, reRoot flag, rapid flag, agreed flag | Request one port transition |
| 15 | fields of opcode 13, observation, Hello Time 2, edge flag, wasActive flag, received flag, propagated flag | Inspect one rapid topology change step |
| 16 | fields of opcode 13, source Port ID 2, list of TC inputs | Select propagation and FDB flush targets |
| 17 | length 2, untagged IEEE 802.3 frame without FCS | Inspect an LLC-encapsulated RST BPDU |
| 18 | elapsed seconds 4, enabled flag, advertisement, timers, length 2, untagged frame without FCS | Update one received-information row |
| 19 | fields of opcode 13, target Port ID 2, length 2, untagged frame without FCS | Apply one arrival and reselect roles on the resulting snapshot |
| 20 | fields of opcode 19, list of observations | Check a new Proposal against the resulting roles |
| 21 | fields of opcode 20, list of (additional seconds 4, list of observations) | Track one Proposal through discard completion |
| 22 | fields of opcode 21 | Attempt Agreement before each poll and twice at the end |
| 23 | fields of opcode 21, source MAC 6, one observation, Max Age 2, Hello Time 2, Forward Delay 2 | Prepare an Agreement frame |
| 24 | fields of opcode 23, TxHoldCount 1 | Check Agreement transmit eligibility and update the sending port |
| 25 | fields of opcode 24, with wait samples in place of polls | Recheck a deferred Agreement before retrying |
| 26 | fields of opcode 21, source MAC 6, Max Age 2, Hello Time 2, Forward Delay 2, TxHoldCount 1 | Run an Agreement exchange |
| 27 | proposing port, length 2, transmitted frame, list of (current proposing port, capture epoch 8, length 2, capture) | Check Agreement receipt on the proposing side |
| 28 | fields of opcode 13, optional (proposing port, length 2, transmitted frame), Agreement input, length 2, capture | Check receipt and request a phase on the same snapshot |
| 29 | fields of opcode 28, command generation 8, list of (seconds 4, current generation 8, reported generation 8, observation) | Confirm the requested phase across controller samples |
| 30 | fields of opcode 13, Hello Time 2, list of (optional (command generation 8, Agreement input), seconds 4, current generation 8, reported generation 8, observation) | Track local topology changes across phase confirmations |
| 31 | fields of opcode 30 with each sample extended by snapshot stamp 8, list of (stamp 8, observation, edge flag) | Select propagation and flush targets at each confirmation |
| 32 | fields of opcode 31 | Apply a local TC to the selected recipient timers |
| 33 | fields of opcode 32, configuration generation 8, list of (RSTP Port ID 2, bridge port ID 2) | Plan FDB flushes against the current bridge configuration |
| 34 | configuration generation 8, list of bridge port IDs (2 each) | Prepare ordered FlushPort commands for one plan |
| 35 | VID 2, list of (bridge ID 8, bridge ID 8) | Check a fixed VLAN forwarding graph for cycles |
| 36 | VID 2, stamp 8, local bridge ID 8, expected generation 8, expected sequence 8, list of remote bridges, list of cables | Derive and check the graph from port snapshots |
| 37 | Opcode 36 fields, target stamp 8, list of target bridges | Check arbitrary endpoint order on the same cables |
| 38 | Opcode 36 fields, release flag, start 8, checkpoint 8, end 8, list of plans | Prepare one phase of an STP change |
| 39 | Opcode 36 fields, start 8, checkpoint 8, end 8, list of plans | Confirm a complete final STP observation |
| 40 | length 2, LACPDU bytes (up to 4096) | Inspect a version 1 payload without changing the bridge |
| 41 | Same as opcode 40 | Inspect Actor and Partner state flags without changing the bridge |
| 42 | local system ID 8, key 2, port priority 2, port 2, state 1, then opcode 40 fields | Check received Partner information against the local Actor |
| 43 | Same as opcode 42 | Compute the operational snapshot after recording a received LACPDU |
| 44 | Opcode 43 result body, seconds remaining 1, length 2, optional LACPDU bytes (up to 4096) | Evaluate one receive step from Current |
| 45 | Opcode 44 result body, administrative Actor state 1, administrative Partner 15, point-to-point flag 1, length 2, optional LACPDU bytes (up to 4096) | Evaluate one receive step from Expired |
| 46 | Fields of opcode 26, point-to-point flag 1 | Run an Agreement exchange with explicit link type |
| 47 | Same as opcode 45 | Evaluate one receive step from Defaulted |
| 48 | First 50 bytes of opcode 45, BEGIN flag 1, operational flag 1 | Check global Receive transitions before handling any LACPDU |
| 49 | Opcode 48 fields, elapsed seconds 1, length 2, optional LACPDU bytes (up to 4096) | Evaluate the first Expired interval after link restoration |
| 50 | Operational Actor 15, previous Partner 15, selection 1, NTT 1, length 2, LACPDU bytes (up to 4096) | Apply updateSelected and updateNTT and record the arrival |
| 51 | Mode 1, remaining seconds 1, NTT 1, BEGIN 1, operational 1, txOpportunity 1, Actor 15, Partner 15, Collector Max Delay 2 | Evaluate one LACP transmit opportunity |
| 52 | Actor 15, Partner 15, operational 1, attached 1, Ready 1, Wtr_Waiting 1, count 2, aggregator rows | Select an aggregator for an Unselected port |
| 53 | Assignment 4, Mux 12, BEGIN 1, Wtr_Revertive 1, receipt present 1, optional receipt 6 | Request, confirm or revoke an LACP attachment |
| 54 | Assignment 4, Mux 12, BEGIN 1, Wtr_Revertive 1, operational 1, interval 2, elapsed 2, release 1 | Check recovery of an attached LACP port |
| 55 | Opcode 54 body, Partner operational state 1, coupled control 1 | Apply Partner state to an attached LACP port |
| 56 | Aggregator ID 2, enabled 1, count 2, member rows | Query LAG availability |
| 57 | Generation 8, sequence 8, list of links, opcode 56 body | Commit a full STP snapshot with one logical LAG |
| 58 | Opcode 13 body, full Port ID 2, logical port ID 2, port admin 1, aggregator enabled 1, delay 2, command generation 8, list of opcode 56 member rows, list of opcode 29 samples | Re-elect RSTP roles on a LAG change and poll discard |
| 59 | Payload length 2, LLDPDU | Inspect mandatory LLDP TLVs with MAC identifiers |
| 60 | Elapsed seconds 4, list of neighbors, optional (local port 2, payload length 2, LLDPDU) | Age a snapshot and apply one optional arrival |

Opcodes 3, 7 and 57 share one strictly increasing sequence per generation.
Flush requires an accepted link snapshot, the current generation and a
configured port. A successful flush consumes the sequence even on an empty
port and preserves all link states. A rejected flush consumes nothing.
To change several ports send separate requests. Each commits independently.

Frames exclude the FCS. Up to 4096 input bytes can be sent to exercise malformed
inputs. Port and link lists carry up to 256 records, including an oversized
candidate that the bridge can reject. Other lists carry up to 4096 entries each.
The body size limit still applies.

| Record | Fields in wire order |
|---|---|
| Port | ID 2, admin flag, isolated flag, hairpin flag, trunk flag, optional PVID 2, list of allowed VIDs 2 each, ingress ACL, egress ACL |
| ACL | list of Ethernet rules, list of IPv4 rules |
| Ethernet rule | optional source 6, optional destination 6, optional VID 2, optional EtherType 2, action 1 (0 deny, 1 permit, 2 delegate to IPv4) |
| IPv4 rule | source 4, destination 4, source prefix 1, destination prefix 1, protocol 1, source low 2, source high 2, destination low 2, destination high 2, permit flag |
| Link | ID 2, mode 1 (0 discarding, 1 learning, 2 forwarding), blocked flag |
| Advertisement | receiving port ID 2, local path cost 4, length 2, RST BPDU bytes (up to 4096) |
| Observation | local port ID 2, local role code 1, selected flag, updating flag, learning flag, forwarding flag |
| TC input | observation, Hello Time 2, edge flag, wasActive flag, received flag, propagated flag |
| Timers | nine 4-byte values in order helloWhen, tcWhile, fdWhile, rcvdInfoWhile, rrWhile, rbWhile, mdelayWhile, edgeDelayWhile, txCount |

## Replies

A fully received but malformed request, including one with trailing bytes,
returns the single byte 2 and leaves the bridge untouched. Otherwise the body
starts with the accepted flag, generation 8, sequence 8, tick 8 and a list of
outputs. An output contains port 2, length 2, then 14–1518 Ethernet bytes.
Only opcode 4 returns individual outputs. A rejected transition has an accepted
flag of zero. Reset and snapshot return one.

Opcode 5 appends a **four-byte** entry count, at most 65535, then the entries
in FDB order. Each contains VID 2, MAC 8 (low 48 bits), port 2 and last seen 8.

Opcode 6 appends output count 8 and checksum 8. The accepted flag is one if
all iterations were accepted. Each iteration uses the preceding state and no
tick intervenes. The checksum starts at zero. For every output in order,
process the numeric port, numeric frame length and each frame byte by
`sum = (31 * sum + value) mod 2^64`. This is a benchmark consistency check.
Timing includes this calculation, the transitions and one exchange with the
driver. No FDB snapshot is copied on this path.

Opcode 8 accepts up to 4096 bytes in the request envelope. A [profile](../DESIGN.md#rst-bpdu-profile)
rejection returns the ordinary header with acceptance zero. On success, the
header has acceptance one, followed by nine unsigned 8-byte values in order
of flags, root ID, cost, sender ID, port ID, message age, max age, hello time
and forward delay. The last 36 bytes are the re-encoded payload. This test
command produces zero forwarding outputs. Its payload excludes LLC and padding.

Opcode 9 rejects the entire pair with an ordinary negative header if either
payload fails the profile or either path cost overflows. On success the header
is followed by two reports in request order. Each has seven one-byte fields
(TC, proposal, role code, learning, forwarding, agreement, re-encoded flags)
and the root path vector (root ID 8, total cost 4, sender ID 8, sender port 2,
receiving port 2). The last two bytes compare the message vectors and the
root path vectors respectively. Zero means equal, 1 prefers A, 2 prefers B.
Both responses have zero forwarding outputs.

Opcode 10 carries an [ordered snapshot](../DESIGN.md#root-port-selection).
The envelope allows 0–256 advertisements so the core can reject the 256th.
A malformed envelope returns byte 2. A bad payload or invalid snapshot gives
the ordinary negative header. Success appends one 24-byte vector in the same
field order as opcode 9. A receiving port of zero denotes the local bridge.
No response contains forwarding outputs or changes the active bridge.

Opcode 11 uses the same envelope limit and rejection rules as opcode 10.
A zero payload length means no stored message. A nonempty payload must
decode as a [current advertisement](../DESIGN.md#local-port-roles).
Success appends the 24-byte root vector and one byte per input port in
request order (0 Disabled, 1 Root, 2 Designated, 3 Alternate, 4 Backup).
These local codes are separate from the two wire flag bits. The command
neither changes the bridge nor produces forwarding outputs.

Opcode 12 takes up to 256 observations using opcode 11 role codes. Invalid
codes, invalid flags and malformed envelopes return byte 2. An inconsistent
snapshot or ineligible target gives an ordinary negative header. Success
appends the [readiness flag](../DESIGN.md#proposal-synchronization) and a
discard flag per input port in order. A valid request can be pending.
The command produces no outputs and never changes the bridge.

Opcode 13 accepts up to 256 rows in the envelope. Timer durations use
1/256 second and txCount counts transmissions. The caller supplies the
remaining durations, including zero for an absent or expired message.
A malformed envelope returns byte 2. A payload, timer or election failure
returns an ordinary negative header. Success appends three sections in
input order with counts implied by the request.

1. The opcode 11 report (one 24-byte root vector followed by one role per port).
2. One 4-byte [initial lifetime](../DESIGN.md#port-timers) per input message,
   zero for an empty input port.
3. For each port, a flag indicating a surviving message followed by the nine
   updated values. Keep the original message bytes only where this flag is set.

The command does not advance bridge time, apply links or produce outputs.

Opcode 14 appends the [control inputs](../DESIGN.md#port-state-transitions)
to an opcode 13 request body, with opcode 14 replacing the first byte.
The observation identifies one target by its full Port ID. Delay is the
effective reload value in 1/256 second units. Invalid flags and role codes
or a malformed envelope return byte 2. A bad snapshot, absent target or delay
below 256 yields the ordinary negative header.

On success the ordinary positive header has zero forwarding outputs. The
six bytes that follow give the elected role (one byte, opcode 11 codes),
requested phase (one byte, 0 Discarding, 1 Learning, 2 Forwarding) and
next fdWhile (four bytes). No clocks or link states are committed.

Opcode 15 uses the same timed snapshot as opcode 13. Supply the confirmed
observation after expiry, Hello Time in 1/256 second units and the four
[topology change inputs](../DESIGN.md#topology-change-signals). The last two
flags represent a fresh TC from the wire and propagation from another local
port respectively. A malformed envelope, role code or flag returns byte 2.
Invalid snapshots, missing targets, stale roles, unstable selection,
forwarding without learning or Hello Time below 256 yield a negative header.

On success the positive header with zero outputs is followed by four flags
in order (active, detected, propagate, newInfo) and the next tcWhile (4 bytes).
The caller carries active into wasActive. No bridge state changes.

Opcode 16 takes one TC input per timed row in order. Each list has an
envelope limit of 256 and a model limit of 255. Malformed fields, excessive
envelope counts and trailing bytes return byte 2. An invalid snapshot,
absent source or any invalid or mismatched sample yields a negative header.
On success the positive header with zero outputs is followed by one flag
per row, without another count. Each true flag selects that position for
[propagation and FDB flushing](../DESIGN.md#topology-change-targets).
A quiet source returns all zero flags. No event is applied to the bridge.

Opcode 17 accepts up to 4096 bytes in the request envelope. Malformed
envelopes return byte 2. A [framing](../DESIGN.md#rst-bpdu-framing) or BPDU
error returns a negative header. A positive header has zero outputs and is
followed by the source address (6 bytes), re-encoded BPDU (36 bytes),
padding length (2 bytes), the padding itself (0 or 7 bytes) and the full
re-encoded frame (53 or 60 bytes). The query leaves the bridge unchanged.

Opcode 18 uses one timed row in the format of opcode 13, without a count.
The envelope limit is 4096 bytes per byte string. An envelope error yields
byte 2. A malformed stored payload or inconsistent row yields a negative
header. Success returns a positive header with zero outputs, an action byte
(0 ignored, 1 recorded, 2 repeated) and the resulting enabled flag,
advertisement and timers in request order. An empty advertisement body
denotes no stored message. A malformed incoming frame still advances the
row's clocks. Carry the row into the next [reception](../DESIGN.md#rstp-reception).
The command leaves the bridge unchanged.

Opcode 19 takes the original timed snapshot and one capture. Envelope
errors, more than 256 rows or a byte string over 4096 bytes yield byte 2.
An invalid row, more than 255 ports, a missing full target ID or a failed
election yields only the negative header. Success returns the positive
header with zero outputs, the action byte from opcode 18, the 24-byte root
vector, one role byte per port and all resulting timed rows in input order.
Neither sequence repeats the port count. An ignored capture can still
change roles through expiry. The [snapshot step](../DESIGN.md#rstp-snapshot-reception)
leaves the bridge unchanged.

Opcode 20 adds observations in the format of opcode 12. An invalid envelope,
role code, boolean or observation count above 256 returns byte 2. An invalid
arrival returns only the negative header. Success returns the complete
opcode 19 reply followed by a plan presence flag. If present, the plan
contains a ready flag and one discard flag per port in order. An ignored
frame or mismatched observation returns the arrival with no plan. A pending
[Proposal](../DESIGN.md#fresh-proposal) has a present plan with ready zero.
This query leaves the bridge unchanged.

Opcode 21 allows 0–256 polls. Each observation list has the same envelope
limit as opcode 20. Format errors return byte 2. A failed start, failed
timer step or poll after a terminal result returns only a negative header.
On success the positive header is followed by the final 24-byte root vector,
one role byte per port, all final timed rows in input order and the optional
plan in the format of opcode 20. There is no action byte or repeated row
count. Cancellation preserves the updated rows with the plan absent.
The [round](../DESIGN.md#pending-proposal) lives only within this query.

Opcode 22 uses the same input and error handling. Each poll must follow
an empty take on a pending round. After the final sample the driver calls
[`take_agreement`](../DESIGN.md#agreement-request) twice, passing the
returned round to the next call. The positive header is followed by both
optional requests in order. Each starts with a presence flag, followed
when present by the bridge ID (8 bytes), receiving Port ID (2 bytes) and
elected root vector (24 bytes). The second flag must be zero. The remaining
bytes follow opcode 21 after its header and describe the residual state.
Taking a ready plan clears it. A pending plan keeps its discard mask.

Opcode 23 takes the [Agreement frame](../DESIGN.md#agreement-frame) twice
after the last sample. The extra observation confirms the transmitting port.
The three configured times use ticks of 1/256 second. Envelope errors and
failed polls follow opcode 21. After a positive header, a presence flag
precedes the optional 60-byte frame without FCS. The next byte reports
whether the second attempt succeeded and must be zero. The rest follows
opcode 21 after its header. Invalid output parameters suppress the frame
and leave the round unchanged. This query does not transmit.

Opcode 24 calls [`release_agreement`](../DESIGN.md#agreement-transmit-eligibility)
twice with the same parameters, passing the resulting round to the second
call. It uses the response layout of opcode 23. A missing limit is a
malformed request. A limit outside 1–10, a zero Hello timer or a count at
or above the limit suppresses the frame and preserves the round after
the last sample. On success the residual snapshot shows the reloaded
Hello timer and incremented count only on the transmitting port.

Opcode 25 uses the layout of opcode 24. Each of the 0–256 samples
calls [`wait_agreement`](../DESIGN.md#deferred-agreement) with the supplied
limit and Hello Time. A wait requires a ready plan and either zero seconds
for a timer already at zero or one second for a live timer with the count
at or above the limit. An invalid wait returns only the negative header.
Cancellation or renewed discard on the last sample returns the resulting
snapshot without a frame. After the samples the same two release attempts
as in opcode 24 run, using the supplied transmit observation. Zero samples
skip the wait checks. Envelope errors still return byte 2.

Opcode 26 runs an [Agreement exchange](../DESIGN.md#agreement-exchange)
on a known point-to-point link.
The 0–256 samples use the opcode 21 layout. A pending plan polls for
discard completion and a ready plan applies the opcode 25 wait guard.
The fixed configuration follows the samples. Times are in 1/256 second.
There is no extra transmit observation. The last sample supplies the
target state, or the initial sample if the list is empty. Both release
attempts and the response layout follow opcode 24. A step after cancellation
or an invalid wait returns the negative header. A malformed envelope
returns byte 2.

Opcode 46 adds one flag after TxHoldCount. Value 1 is equivalent to opcode
26. Value 0 selects a shared link. A successful arrival returns the updated
rows and election with neither a plan nor a frame. A subsequent poll in
that request returns the negative header. A missing or invalid flag returns
byte 2. The medium must remain fixed throughout the exchange.

Opcode 27 checks [Agreement receipt](../DESIGN.md#agreement-receipt).
Each proposing port contains epoch (8), bridge ID (8), root ID (8),
path cost (4), one opcode 12 observation, rapid flag and point-to-point
flag. The epoch is local metadata. Use zero-length captures to report
port changes alone. Up to 256 events are allowed, each frame up to 4096
bytes. Malformed envelopes return byte 2. Invalid initial Proposals return
only the negative header. A positive header is followed by two flags per
event in order, Agreement accepted and Proposal still outstanding. Both
flags remain zero after closure. The command leaves bridge state unchanged.

Opcode 28 combines [receipt and a port transition](../DESIGN.md#agreement-and-port-transition).
A present offer uses the opcode 27 proposing port and transmitted frame.
An absent offer represents a closed exchange. The Agreement input contains
an observation, delay (2), sync, disputed, reRoot, rapid and point-to-point
flags, current epoch (8) and capture epoch (8). The election supplies the
current root and cost. Both frames have the usual 4096-byte limit.

Malformed envelopes return byte 2. An invalid supplied Proposal, invalid
timer step, missing target or delay below 256 returns the negative header.
A positive header precedes the accepted and still-pending flags, the opcode
14 role, phase and delay, then the elected vector, roles and timed rows as
in opcode 19 without the action byte. The rows show the state before the
controller applies the request.

Opcode 29 adds [phase confirmation](../DESIGN.md#port-phase-confirmation).
Supply up to 256 samples. Each interval starts at the preceding snapshot,
initially the result of opcode 28. The command generation and both sample
generations are independent of the Proposal epochs.

A positive reply starts with the opcode 28 header, Agreement flags and
requested change. Two flags per sample follow in order, phase confirmed
and command still pending. Both remain zero on subsequent samples after
confirmation or cancellation. The final vector, roles and timed rows include
all elapsed intervals and any confirmed delay update. With zero samples the
reply is identical to opcode 28. Invalid timer steps return only the negative
header. Malformed envelopes return byte 2. Bridge state is unchanged.

Opcode 30 follows [local topology changes](../DESIGN.md#confirmed-topology-changes)
through 1–256 samples. Start with no active ports or pending command and apply
the initial opcode 13 interval once. A present command replaces the pending
command using opcode 28's Agreement input in rapid mode with zero elapsed
time, no outstanding Proposal and an empty capture. An absent command keeps
the preceding pending value. Each sample then advances the given interval and
checks the report as in opcode 29.

After a positive header each sample returns a command-pending flag and an
optional opcode 15 signal (presence flag, active, detected, propagate, newInfo
and tcWhile). The signal is present exactly on confirmation, including confirmed
inactive states. The final vector, roles and timed rows follow the last sample.
A bad snapshot, invalid command, non-rapid command or Hello Time below 256
returns only the negative header. Malformed envelopes return byte 2. The trace
has private history and leaves the persistent bridge unchanged.

Opcode 31 adds [confirmed target selection](../DESIGN.md#confirmed-topology-change-targets).
Append the current snapshot stamp and port list immediately after each
opcode 30 report observation. Include one current observation per timed
row in order, including the source and edge ports. The list accepts up to
256 records so the model can reject the oversized case. Stamps are distinct
from command generations.

After each pending flag and optional signal, the reply adds one target flag
per timed row in order. The final vector, roles and rows follow all samples.
An incoherent snapshot, a stamp mismatch or a conflict with a confirmed source
returns only the negative header, even after earlier valid samples. A coherent
sample with no detection yields all zero flags. Malformed envelopes return
byte 2. No propagation or flush is executed.

Opcode 32 uses the same request and rejection rules as opcode 31. It applies
[one hop of TC propagation](../DESIGN.md#confirmed-tc-propagation) to each
sample. The source signal and target flags retain their opcode 31 layout.
Immediately after the target flags, read one recipient newInfo flag per timed
row in the same order. The source's own newInfo stays in its optional signal.
The final rows include recipient timer updates. The trace never transmits
frames or flushes the persistent bridge.

Opcode 33 appends one [mapping](../DESIGN.md#fdb-flush-planning) after
the entire opcode 32 trace. Supply one binding per timed row in order,
including the source. The list accepts at most 256 records for decoding.
After each sample's recipient newInfo flags, the reply adds the configuration
generation (8 bytes) and a list of bridge port IDs (2 bytes each) in target
order. A quiet sample has a zero count. A stale, incomplete or duplicate
mapping returns only the negative header. Malformed records return byte 2.
The bridge generation, sequence and FDB remain unchanged.

Opcode 34 takes one sample's plan from opcode 33, starting at the
configuration generation. The normal header has zero outputs. On success
a two-byte count and that many 19-byte opcode 7 request bodies follow.
Each body contains opcode 7, generation, sequence and port ID. Supply the
usual four-byte length separately when dispatching each body.

[Preparation](../DESIGN.md#ordered-flush-commands) uses the live bridge
sequence and leaves the bridge unchanged. A current empty plan returns
count zero. A stale or zero generation, more than 255 IDs, duplicate or
unknown IDs, missing links for a nonempty plan or insufficient sequence
space returns only the negative header. Malformed requests, including
counts above 256, return byte 2.

Opcode 35 inspects a [static forwarding graph](../DESIGN.md#static-forwarding-graph)
without changing the persistent bridge. Include every active wire once.
Its endpoints are unordered. Separate records for the same pair represent
parallel links. The reply contains only the normal header with zero outputs.
Acceptance requires VID 1–4094 and an acyclic graph. A malformed record or
more than 4096 wires returns byte 2.

Opcode 36 applies [port graph projection](../DESIGN.md#port-graph-projection).
The local configuration and links come from the persistent bridge. The
expected generation and sequence must match its current counters.

- A remote bridge carries bridge ID 8, stamp 8, generation 8, sequence 8,
  capacity 4, TTL 8, list of ports and list of links. Use the same records
  as opcodes 1 and 3. Remote counters must be nonzero. The controller
  supplies their freshness and one common stamp across all bridges.
- A cable carries two endpoints, each a bridge ID 8 and port ID 2.

A valid request returns the positive header with zero outputs, an acyclic
flag and a list of active wires in opcode 35 format, in cable order.
A cycle clears the flag. An invalid snapshot or wiring returns only the
negative header. Malformed requests return byte 2. The bridge is unchanged.

Opcode 37 checks [port graph transitions](../DESIGN.md#port-graph-transitions).
Append a strictly later stamp and the target snapshots in remote bridge
format, including the local bridge if wired. The initial local state still
comes from the persistent bridge. Target counters must be nonzero. The
controller supplies a coherent target plan for the same endpoint IDs.

The reply uses opcode 36 format. Its list includes each cable that can
forward for any combination of the two endpoint states. A clear flag means
a cycle is possible. Invalid combinations reject the entire request even
if both snapshots alone are valid. No changes are applied.

Opcode 38 prepares [staged changes](../DESIGN.md#staged-changes) across
all VLANs with fixed configurations. The VID in the request is checked
first. Both phases also check every VID allowed on any participating
port, even when only remote bridges carry it. The reply still contains
one command per bridge. Supply the current local counters and
remote snapshots in opcode 36 format. The three stamps must increase.
Use the start stamp for the current round with release clear and the
checkpoint stamp with release set.

Each plan contains bridge ID 8, original generation 8, original sequence 8,
original link list and target link list. Use opcode 3 link records. Include
the local bridge first and each remote in snapshot order, up to 4096 plans
in total. Keep the same plans, stamps, VID and cables across calls.

The positive header with zero outputs precedes a list of bridge ID 8 and
one opcode 3 request body per plan. With release clear, every bridge must
match the original snapshot. The reply requests the blocking state at
sequence + 1. With release set, each bridge must match that exact state,
generation and sequence before the reply can request the target at
sequence + 2. Even unchanged bridges participate. Both phases must pass
the forest check. Any failure returns only the negative header. Malformed
requests return byte 2. This operation never dispatches commands.

Opcode 39 checks [final confirmation](../PROOFS.md#final-stp-confirmation).
Use the same plans, VID, wiring and three stamps as opcode 38. Omit the
release flag. Supply the end stamp as the current stamp and report the
actual final generation, sequence and ordered links for each remote
bridge. The local report comes from persistent state after checking the
expected local counters.

Every participant, including unchanged bridges, must match the target
at its original generation and original sequence + 2. The driver also
rechecks the plan across all VLANs. It returns only the normal header
with zero outputs. A stale, incomplete or unsafe round clears acceptance.
Malformed input returns byte 2. This read-only check issues no commands.

Opcode 40 takes a [fixed-size LACPDU](../DESIGN.md#lacp-version-1-payload)
starting at the Slow Protocols subtype. A malformed envelope returns byte 2.
An unsupported payload returns only a negative header with zero outputs.
On success the positive header with zero outputs precedes eleven unsigned
eight-byte numbers. Actor and Partner each supply the combined system
identifier, key, port priority, port number and state, in that order.
Collector delay follows. The final 110 bytes are the canonical encoding.

Opcode 41 has the same input and rejection rules as opcode 40. On success
the positive header with zero outputs precedes two nine-byte blocks, Actor
first and Partner second. Each block contains eight individual flags in
[increasing mask order](../DESIGN.md#lacp-state-bits), followed by the
re-encoded state octet.

Opcode 42 takes the local port's operational fields followed by the length
and received LACPDU. The system ID includes priority in the high 16 bits.
On successful decoding the positive header with zero outputs precedes
three flags in order, [matches, maintained and synchronization](../DESIGN.md#lacp-partner-synchronization).
A mismatch is a valid comparison. An unsupported payload returns only
the negative header and malformed requests return byte 2. This operation
leaves the bridge unchanged.

Opcode 43 uses the same input and rejection rules as opcode 42. On success
the positive header with zero outputs precedes two 15-byte records, updated
local Actor first and operational Partner second. Each uses the local field
order and widths of opcode 42. Two more bytes give the Partner version
and receive timeout in seconds. The driver returns the [snapshot](../DESIGN.md#recording-a-received-lacpdu)
to the caller without storing it or advancing time.

Opcode 44 takes the 32-byte snapshot without a response header. Supply
remaining seconds after accounting for elapsed time. A zero length or
a payload rejected by the version 1 decoder counts as no arrival, so
an unsupported packet cannot prevent expiry. A malformed request returns
byte 2. An inconsistent [Current sample](../DESIGN.md#lacp-current-expiry)
returns only the negative header. On success the positive header with
zero outputs precedes the updated snapshot and one byte of remaining
time. The local Expired flag identifies a transition to Expired.
The driver leaves the bridge unchanged.

Opcode 45 starts with the 33-byte sample in the opcode 44 response
format. The administrative Partner uses the opcode 42 field order.
The point-to-point flag must be 0 or 1. Payload handling, response
layout and error encoding follow opcode 44. An inconsistent
[Expired sample](../DESIGN.md#lacp-expired-recovery-and-defaults)
is rejected even with a valid arrival. In the resulting local state,
Expired means still waiting, Defaulted means the administrative
defaults took effect and both bits clear means recovery to Current.

Opcode 47 uses the request and result layout of opcode 45. Pass the
[Defaulted sample](../DESIGN.md#lacp-defaulted-recovery) with zero time
remaining and the same administrative settings. An inconsistent sample
is rejected before recovery. Absent or undecodable payloads preserve
the sample. A decoded LACPDU restores Current and reloads the timer.

Opcode 48 takes the 33-byte receive sample and 17 administrative bytes
before the two flags. No packet follows. All three flags including the
point-to-point indication are strict booleans. A well-formed request
returns an accepted header followed by 0 for no override, or 1 for
[PortDisabled](../DESIGN.md#lacp-initialize-and-portdisabled). Only the
latter carries an Unselected request flag and the resulting 33-byte
sample. A clear request flag preserves the caller's selection.

Opcode 49 uses the original disabled sample, excluding both response
flags. Elapsed time starts at link restoration. Supply 0 through 3
seconds and at most the first fresh packet. The response layout follows
opcode 44. While waiting, Expired is set and Defaulted may also be set.
Keep the original input for subsequent polls until Expired clears.
See [link restoration](../DESIGN.md#lacp-link-restoration) for rejection
conditions and controller responsibilities.

Opcode 50 takes two opcode 42 information records before an admitted
arrival. Selection uses 0 for Unselected, 1 for Standby and 2 for Selected.
NTT uses 0 or 1. Invalid codes and malformed requests return byte 2.
An absent or undecodable packet returns only the negative header.
On success the positive header with zero outputs precedes the updated
selection and NTT bytes, then the 33-byte opcode 44 sample. The caller
commits this [Current entry](../DESIGN.md#lacp-current-entry) as a unit.
The bridge stays unchanged.

Opcode 51 takes a [transmit clock](../DESIGN.md#lacp-periodic-transmission)
and current operational records in opcode 42 field order. Mode 0 is
NoTx, 1 is Fast and 2 is Slow. All four flags are strict booleans.
Malformed records return byte 2. A timer above the mode limit returns
only the negative header. A positive header with zero bridge outputs
precedes the new mode, remaining seconds, NTT and packet-present flag
(one byte each). If present, one canonical 110-byte payload follows.
The driver returns it to the caller without storing the clock or
transmitting on a physical interface.

Opcode 52 takes two operational records in opcode 42 order and four
strict flags. Each row carries ID 2, System ID 8, Key 2, enabled flag 1
and occupancy 1. Use 0 for vacant, 1 for exclusive or 2 for shared.
Only shared rows append Partner System ID 8 and Partner Key 2.
Unknown codes, malformed records and counts above 4096 return byte 2.
The [selection rules](../DESIGN.md#lacp-aggregator-selection) reject
ineligible ports and inconsistent inventories, including more than
255 rows, with only the negative header. A positive header with zero
outputs precedes the ID 2, selection 1 and Ready 1. No match returns
three zero values. A match returns a nonzero ID, 2 and 1. The driver
leaves the bridge and reservations unchanged.

Opcode 53 takes the opcode 52 result body with the current selection
and Ready. The Mux record contains target ID 2, attempt 4, attached 1,
Actor state 1, NTT 1, wtrWhile 2 and Wtr_Waiting 1. The receipt gives
the target ID 2 and attempt 4. Use opcode 50 selection codes and strict
boolean flags. Invalid codes or framing return byte 2. A rejected
[binding step](../DESIGN.md#lacp-mux-binding) returns the negative
header alone. A positive header with zero bridge outputs precedes
action 1 (0 idle, 1 attach, 2 detach), updated Ready 1 and Mux 12.
Attach targets the returned ID and attempt. Detach revokes the input
binding. The driver stores no port state.

Opcode 54 uses the same fields through Wtr_Revertive. Supply the interval
(0 through 32767) and new uninterrupted uptime in whole seconds, plus
the Selection Logic release flag. Boolean and framing errors return byte 2.
A rejected [recovery step](../DESIGN.md#lacp-wait-to-restore) returns
the negative header alone. Success appends one eligibility byte to the
opcode 53 positive response. Idle retains the binding. Detach cancels
recovery. Eligibility permits evaluation of the next Mux state only.

Opcode 55 includes recovery in the same step. Supply the Partner state
byte from Receive and a strict boolean for coupled control. Response
framing and error codes match opcode 54. When eligible, read the new
[permissions](../DESIGN.md#lacp-mux-operation) from Actor state bits
3 (Synchronization), 4 (Collecting) and 5 (Distributing), numbered from
zero at the least significant bit. An idle binding action can still change
traffic permissions and NTT. The caller owns all physical effects.

Opcode 56 takes rows in ascending order by port number. Each row has
a two-byte port number and a twelve-byte Mux record as in opcode 53.
Supply the committed [snapshot](../DESIGN.md#lag-availability) after
all port changes. Invalid framing, non-boolean flags or a count above
4096 return byte 2. A decoded but inconsistent snapshot, a zero target
or more than 255 rows returns the negative header alone. A valid query
returns the positive header with zero bridge outputs and one operational
byte (0 down, 1 up). The driver stores no membership state.

Opcode 57 uses the aggregator ID as the [logical port ID](../DESIGN.md#logical-lag-link).
It returns the ordinary control header with zero outputs. Success means
the snapshot committed and consumed the sequence. Only a positive opcode
56 decision retains the requested mode for this port. A down group or a
decoded but invalid member inventory commits discarding. The bridge
preserves the blocked flag, other links and FDB. Missing targets, invalid
link vectors and stale updates return a negative header. Framing errors
return byte 2. Neither kind of rejection changes bridge state.

Opcode 58 reads the **previous effective** enabled bit from the timed row.
The [LAG election](../DESIGN.md#rstp-election-on-lag-changes) uses the
logical ID as aggregator ID. Supply the delay in 1/256 s units (at least
256) and up to 256 phase samples. A positive header precedes a flag for
an initial discard request, then the confirmed and pending flags for
each sample, then the final vector, roles and full timed rows as in
opcode 29. With no request, samples only age the snapshot. A decoded
invalid membership disables the target. A failed election or timer step
returns the negative header alone. Framing errors return byte 2.
The query leaves the bridge unchanged.

Opcode 59 reads one [minimal LLDPDU](../DESIGN.md#lldp-mandatory-tlvs).
A positive header precedes the Chassis ID MAC (6), Port ID MAC (6), TTL
in seconds widened to 8 bytes and the re-encoded LLDPDU (24). An unsupported
or malformed payload returns only the negative header. Invalid framing,
including a declared length above 4096, returns byte 2. Bridge state is unchanged.

Opcode 60 uses [neighbor rows](../DESIGN.md#lldp-neighbor-lifetime) containing
local port (2), Chassis ID MAC (6), Port ID MAC (6) and remaining seconds (2).
An arrival uses the opcode 59 payload. An absent arrival only advances time.
A positive header precedes the complete new list including its two-byte count.
When a new key cannot fit, the list contains only the aged survivors.
Invalid snapshots, zero arrival ports and rejected LLDPDUs return only the
negative header. Framing errors, including more than 256 input rows, return
byte 2. The controller retains the list. Bridge time and state are unchanged.
