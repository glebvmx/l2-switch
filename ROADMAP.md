# Roadmap

## v0.1.0

Work proceeds in dependency order. [Proof status](PROOFS.md) tracks the evidence separately.

1. Pin the compiler and published dependencies. Exercise a linked program and a false contract.
2. Define the state transition. Verify Ethernet II, VLAN handling and atomic configuration.
3. Implement bounded learning, aging, MAC moves and destination selection.
4. Integrate isolation, STP state and two-sided ACLs. Prove the composition and trace properties.
5. Replay at least 1,000 generated traces and test topologies. Compare against Linux bridge inside a disposable VM.
6. Measure packet rate, latency and memory across frame and FDB sizes. Audit the source package in an independent consumer before release.

## Later work

- Indexed FDB. The [chain projection and collision proofs](PROOFS.md#indexed-fdb-research-after-v010) cover the list model. Next, maintain the index in Rattler, prove its consistency with ordered snapshots and compare it with the linear table on the same workloads.
- RSTP and topology changes, followed by a separate study of network-wide loop freedom.
- LACP, LLDP, IGMP snooping and QinQ, each with its own packet and state model.
- Evaluate a HOP NOS adapter after establishing an independently usable switch API.
