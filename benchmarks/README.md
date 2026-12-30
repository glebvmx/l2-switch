# Ryzen measurements

For the subsequent comparison of the linear and indexed FDBs, including concentrated collisions, see [indexed FDB measurements](index.md).

[Raw CSV](ryzen.csv) · [Workloads, validation and measurement method](../harness/bench/README.md)

One exploratory run on an AMD Ryzen 9 5900X on 2026-12-30 at 18:18:52 UTC+03:00 used [4fcc814](https://github.com/glebvmx/rattler-switch/commit/4fcc81434e38e15fa365400603d18958d6fc717e). The driver bytes match the later [proof checkpoint](../evidence/README.md). Each range spans 12 combinations of mode and frame size. Values are observations on a shared machine under concurrent load. In particular the shortest batch took just 0.168 ms.

| FDB entries | Input frames/s | Median round trip, µs | Highest sampled RSS, KiB |
|---:|---:|---:|---:|
| 64 | 353,457–5,969,472 | 9.889–14.698 | 264 |
| 1,024 | 200,710–678,540 | 11.071–24.567 | 420 |
| 16,384 | 22,062–46,031 | 33.434–74.261 | 2,080 |

Each row replays 1,000 inputs, then measures 100 individual request/reply latencies. The CSV includes p50, p95, p99, output count, checksum, RSS and high-water mark. Batch timing includes driver checksums. Round trips include Go, pipes and scheduling. The driver uses an exact linear table. These figures provide no line-rate, NIC or production guarantee.

Set `RATTLER_DRIVER` to the checked executable and run the pinned benchmark without arguments at nice level 15. Retain stdout only after success.

| Artifact | SHA-256 |
|---|---|
| Driver | `2e95bec0cb17776dca53afc53ebc9fa71bef188205438ac256da626c5f314e9e` |
| Go benchmark | `514c1efa065fe1f293d2b3aa4b101e3cfafe1e82c40b1e63678a514a3ab0416c` |
| CSV | `969c26de088cf842ae645d7c8cfce1b7eeaaadc5740e8b2a666e0cba3958b471` |
