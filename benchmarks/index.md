# Indexed and linear FDBs on Ryzen

On 64-byte known unicast with 16,384 sequential keys the indexed driver averaged **43,217 input frames/s** and the linear driver **31,174**. Concentrating every key in one chain reversed the result, with **15,310** and **31,888** respectively. Keeping ordered entries and chain copies also increased sampled memory usage.

## Known unicast, 64 bytes

Each cell shows the linear result followed by the indexed result. Rates are arithmetic means of two batch rates. Latency is the mean of the two per-run p50 round trips. RSS is the larger of the two process samples for that row.

| MAC layout | Entries | Input frames/s | p50, µs | RSS, KiB |
|---|---:|---:|---:|---:|
| Sequential | 64 | 3,743,181 → 4,050,353 | 8.31 → 8.32 | 244 → 272 |
| Sequential | 1,024 | 538,126 → 690,906 | 11.86 → 10.08 | 396 → 444 |
| Sequential | 16,384 | 31,174 → 43,217 | 43.25 → 35.35 | 2,064 → 2,640 |
| One chain | 64 | 3,423,923 → 2,355,410 | 8.47 → 10.38 | 244 → 276 |
| One chain | 1,024 | 492,157 → 268,813 | 10.54 → 14.47 | 392 → 516 |
| One chain | 16,384 | 31,888 → 15,310 | 44.78 → 112.39 | 2,056 → 3,808 |

The [288 raw observations](index.csv) include flood, ACL, learning, 512-byte and 1,518-byte frames, p95, p99 and high-water marks. The 72 combinations of layout, FDB size, frame length and mode each have four runs. Output counts and frame checksums agreed across all four runs of each combination.

## Method and limits

The AMD Ryzen 9 5900X stand ran these measurements on 2026-12-30 from 20:03:52 to 20:04:10 UTC+03:00. For each layout run the retained [Go benchmark](../harness/bench/README.md) in the order linear, indexed, indexed, linear. Set `RATTLER_DRIVER` to the corresponding verified driver. Use the first command for the sequential layout and the second for the single-chain layout.

```sh
nice -n 15 ./bench -count=3000 -samples=200
nice -n 15 ./bench -count=3000 -samples=200 -collisions
```

Prefix each output row with `layout,run,driver` as in the CSV. Runs are numbered 1–4 within a layout. The collision workload multiplies every MAC suffix by 257 while holding the VID constant. The [key test](../harness/bench/main_test.go) checks both MAC fields through the maximum miss ID.

Each batch repeats one source with no clock advance. Every accepted receive still filters the ordered list during learning. The indexed version also maintains a chain, which can be as long as the full list. These are whole-bridge observations including learning, serialization and replay checksums. Round trips include pipes and scheduling. The machine was shared and the shortest batch took 0.46 ms. Two runs per driver do not establish statistical significance or predict NIC throughput.

## Input and result identities

| Artifact | SHA-256 |
|---|---|
| [Linear driver](https://github.com/glebvmx/rattler-switch/blob/f7437579922c460ce764e840f4821bed7ee3ee48/ci/switch.sha256) | `2e95bec0cb17776dca53afc53ebc9fa71bef188205438ac256da626c5f314e9e` |
| [Indexed driver](https://github.com/glebvmx/rattler-switch/blob/b5d379329d06bc7990e4825cfa312fc8d27d3194/ci/switch.sha256) | `52eee2ae080d8d72e4c0b86e3e937b743e93e361faf2879a6ef8c6465eb5aec3` |
| [Benchmark](https://github.com/glebvmx/rattler-switch/tree/58db15a0908bc8217efe9f128304f541e6917099/harness/bench), Go 1.27.5 linux/amd64, `CGO_ENABLED=0 GOAMD64=v1 go build -trimpath -mod=readonly -buildvcs=false -o bench ./harness/bench` | `f2c9e60ea2ee96e397f10c58f53a9431ba8ac8ef040bd59aca240659cb965402` |
| [CSV](index.csv) | `c05a562957cc6618de78a2d3774442a282dc0a072eac3a5d4189d1ff7afc153a` |
