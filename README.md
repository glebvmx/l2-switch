# rattler-switch

[Русский](README.ru.md) · [Design](DESIGN.md) · [Proof obligations](PROOFS.md) · [Roadmap](ROADMAP.md)

A research project for a managed Ethernet switch in [Rattler](https://github.com/glebvmx/rattler). The central question is whether we can prove **the exact set of permitted outputs** of each input frame, including during configuration changes.

For example, suppose VLAN 20 has four ports. A frame arrives on port 1 for a MAC learned on port 2. An egress ACL denies that packet on port 2. The intended result is an empty output list. Flooding to ports 3 and 4 would expose a known destination to other hosts.

This repository is under development. No switch release or production assurance is available. The [evidence matrix](PROOFS.md) distinguishes checked theorems from goals and experiments.

## Check a revision

From a clean checkout on Linux, run

```sh
EXPECTED_SHA=$(git rev-parse HEAD) bash ci/portable.sh
```

This checks project inputs and documents. The isolated stand separately checks the [tool and source pins](ci/inputs.sha256). Its status and independent review are required for the same PR head. A portable pass alone cannot establish a forwarding property.

Licensed under [Apache-2.0](LICENSE). See [NOTICE](NOTICE).
