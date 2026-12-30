# Switch contract for v0.1.0

The unit of reasoning is one bridge. A single writer supplies an ordered stream of events. A pure Rattler transition consumes the state, optional Ethernet bytes and event, returning the next state and a list of (port, bytes) pairs in ascending port order. Only a receive event carries bytes. A malformed event has no effect. Time advances only through an explicit monotone tick.

## Data path

1. Parse Ethernet II without the FCS. Accept at most one 0x8100 tag. Reject truncated headers, 802.3 lengths, stacked tags, reserved VID 4095, invalid source MACs and reserved bridge group addresses.
2. Classify ingress. Access accepts untagged and priority-tagged frames through its PVID. Trunk requires membership in its allowed set and needs an explicit PVID for untagged or VID 0 traffic. Valid VIDs are 1–4094.
3. Apply port state and ingress ACL before learning. A disabled, discarding or blocked port cannot learn or forward. Learning state only updates the FDB. A root or designated role does not authorize forwarding by itself.
4. Learn or refresh a unicast source by (VID, MAC). Moving a key updates its port. A full table accepts replacements but skips new keys. Expire at elapsed time greater than or equal to the configured lifetime, initially 300 seconds.
5. Select only the learned port for a known unicast. Flood unknown destinations, broadcast and ordinary multicast. Suppression of a selected output never turns a hit into a miss.
6. Check each candidate for VID membership, administrative and STP state, isolation, hairpin and egress policy. Two isolated ports cannot exchange traffic. Hairpin defaults to off.
7. Emit untagged on access and tagged on trunk, preserving PCP and DEI when available. Preserve both MAC addresses, EtherType and payload.

An absent ACL permits. An attached ACL evaluates ordered source MAC, destination MAC, VID and EtherType matches, with implicit deny. An IPv4 action delegates to the checked classifier for TCP, UDP and ICMP. Reject invalid, unsupported, truncated or fragmented packets on this path. Require a valid permit decision.

## Management

Validate the whole candidate before replacing a configuration with matching generation. Commit the new generation, clear the FDB and reset port forwarding to discarding together. Reject stale STP snapshots by configuration generation and update sequence. Rejection preserves all prior state.

The test interface carries bounded records between a Go harness and a Rattler process. Go owns external I/O and an independent oracle. The core never reads the clock, a TAP device or an operating system configuration.
