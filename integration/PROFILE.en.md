# Linux bridge and Qedran switch comparison

This is the English reading copy of the [pinned test profile](PROFILE.md). Its scope was fixed before the first run.

A disposable QEMU guest starts with only loopback. Two independent device sets run the same scenario. On one side a process reads TAP, calls `Receive` and writes each output to the corresponding TAP. On the other, veth devices deliver frames to a Linux bridge. AF_PACKET captures real frames on all ports on both sides.

| Port | Allowed VIDs | Untagged input | Output | State |
| --- | --- | --- | --- | --- |
| 1, 2 | 10 | VID 10 | Untagged | Forward |
| 3 | 1, 10, 20, 4094 | Reject | Tagged | Forward |
| 4 | 20 | VID 20 | Untagged | Forward |
| 5 | 10 | VID 10 | Untagged | Discard, Linux state 0 |
| 6 | 1, 10, 20, 4094 | VID 20 | Tagged for all VIDs | Forward |

Ethernet II frames use a valid individual source address, experimental EtherType 0x88b5 and 46, 1499 or 1500 payload bytes including the step number. Each carries at most one 802.1Q tag. PCP and DEI are zero for the first 23 frames. Compare every byte except FCS, output ports and copy counts, ignoring port iteration order. Restore offloaded tags from PACKET_AUXDATA. After every frame compare the complete dynamic FDB by VID, MAC and port. Exclude self, permanent and static kernel entries and timestamps. Each step also specifies expected output and learning.

VLAN filtering is enabled with static port states. STP negotiation, multicast snooping, hairpin, isolation, ACL and control protocols are absent. Linux accepts allowed tagged traffic on an access port while strict access rejects it here, so the comparison excludes that case. Other exclusions are QinQ, priority tags, malformed frames, aging boundaries and a full FDB. Both sides must still agree on every included input.

After 18 frames remove dynamic entries for port 3 across VLANs using [bridge fdb flush](https://man7.org/linux/man-pages/man8/bridge.8@@iproute2.html) with `dev sw3 master dynamic` and the model's `FlushPort`. Compare the five remaining entries and the next five frames. Check flooding on both VIDs, retention of a moved MAC and relearning on the trunk. The command is explicit. BPDU-based port selection and RSTP timers are outside scope.

The last eight frames exercise VIDs 1 and 4094 on trunks 3 and 6. For each VID, send a broadcast followed by two directed frames in opposite directions with PCP 7, DEI 1 and payloads of 1499 and 1500 bytes. The fourth frame moves the MAC to the destination port and checks that matching ingress and egress prevent flooding. After 31 frames and one flush, each side has ten dynamic entries.

Use [vm/run.sh](../vm/run.sh) with a static linux/amd64 integration test binary, ELF driver and `TestLinuxBridge`. The test requires guest init, `rdinit=/init` and `/bin/rattler`. An unexpected interface stops the test before network configuration.
