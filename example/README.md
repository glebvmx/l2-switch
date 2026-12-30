# Verify a bridge client from a separate Bazel module

This client imports `@rattler_switch//bridge:bridge` and calls `init` and `step`. Its total entry point must return zero. It checks the initial generation and time, advances time to 7, then submits an empty Ethernet frame. The tick must succeed, the frame must be rejected, both output lists must be empty and time must remain 7.

Use a clean Git checkout of the switch and the offline Linux stand described in [PROOFS.md](../PROOFS.md). The checkout needs no prior build. Set `STAND` to the prepared input root and `EXPECTED_SHA` to the reviewed full commit. From the checkout root run

```sh
bash example/check.sh "$PWD"
```

The script stages the client in `$STAND/external-check/client`. Its local path override points to the adjacent `switch` symlink to the source checkout. The client takes the lock file and Bazel settings from that checkout. The root module pins STP and ACL because Bazel ignores overrides from imported modules. Consumers must also select the switch's public `@rattler_switch//model:logic` in the Rattler rule.

The check uses its own Bazel output directories, verifies the compiler, compares the linked executable with its verdict, checks for assumptions and runs the client. The `external-check` directory retains the build log, client and proof digests, and a `verified` record with the tested revision. Keep this directory as evidence. The script declines to build over an existing verdict.
