# Research safety

Use disposable, credential-free Linux environments for builds and verification. Review the full commit, build rules and dependency pins before executing them. Keep the heavy stand disconnected from public pull request automation.

Run TAP and Linux bridge tests only in a disposable VM without a host network connection. Never attach a production interface.

For a defect, include a public minimal synthetic input, the commit and the first differing output if disclosure is safe. Withhold private traffic, credentials, machine paths and sensitive details from public issues.
