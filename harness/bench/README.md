# Measuring the bridge on Linux

The command uses the [test stream](../../driver/PROTOCOL.md). Point
`RATTLER_DRIVER` at the verified executable. Use the retained benchmark
executable for a measured build. The equivalent invocation from source is
`go run ./harness/bench`. Save stdout as CSV and check that the command exits
successfully before using any rows. A short smoke test can use
`-fdb=64 -sizes=64,1518 -count=5 -samples=5`.

Each FDB size gets a fresh driver. The default sizes are 64, 1024 and 16384
learned entries. All four ports are trunks admitting VLAN 20. During setup the
driver learns the entire table on port 2 and then switches ports 1–3 to
forwarding. The benchmark checks table size and destination placement before
and after the run. No clock ticks occur. The source is an existing key, so each
receive refreshes or moves it even with the table full.

By default the low 32 bits of each MAC are consecutive IDs starting at 1.
Pass `-collisions` to multiply every ID by 257, including the absent
destination. For one VID all keys then select the same chain. The first
two octets remain `02:00`. The largest possible miss ID is 65,535 and its
product fits in 32 bits. Keep the layout with the CSV when comparing runs.

Every input is a tagged UDP frame. The default lengths of 64, 512 and 1518 bytes
include Ethernet and VLAN headers and exclude the FCS. Each scenario starts
with one untimed receive and checks the exact ports and unchanged bytes.

| Mode | Input | Expected result |
|---|---|---|
| unicast | Port 1, last learned destination | One copy to port 2 |
| flood | Port 1, unknown unicast | Two copies to ports 2 and 3 in order |
| acl | Port 3, last learned destination | Ethernet and IPv4 ingress rules allow UDP destination 53, one copy to port 2 |
| learning | Port 4, last learned destination | Accepted for learning with no output |

`input_pps` divides the replay count (default 1000) by elapsed wall time for
one batch exchange. The driver computes its rolling checksum during this
interval. Go verifies the count and independently computed checksum afterward.
The separate p50, p95 and p99 figures use nearest ranks over individual
receive round trips (default 100 samples), in nanoseconds. They include Go
encoding, pipes, scheduling, the transition and reply decoding. They do not
measure a NIC or physical delivery.

`rss_kib` and `hwm_kib` are the driver's Linux VmRSS and VmHWM in KiB, read
after each row. The high-water mark includes setup and earlier rows at the
same table size. These counters are approximate process measurements.
