---
kind: report
topic: Hare driver and worker verification
audience: users, contributors
date: 2027-01-01
---

# Hare builds on an isolated worker

Run the [offline check](../../scripts/harecheck/check.sh) with the [listed tools](../cookbook/development.md#which-checks-to-run).

```sh
make harecheck
```

Hare hashes the tool modification times and cache path into filenames that can reach the linked symbol table. The check empties the same private `HARECACHE` between comparisons. Changing its path changed the binary in the initial probe. Plain and prefixed builds then agreed on SHA-256 and names for every SSA, typedef, assembly, object and binary file.

## Six-module release build

Three runs per case on Linux x86-64, Ryzen 9 7950X, 32 logical CPUs, shared host. Hare and harec 0.26.3, QBE 1.3, binutils 2.47, Go 1.27.5, `GUST_BUILD_SHIM=off`, `hare build -j2 -R`, two offline worker slots, coordinator `GOMAXPROCS=3`, 3 GiB headless limit. GNU time medians include the worker processes on this host. RSS is the maximum reported for a process. I/O counts use GNU time's filesystem units. The OS page cache remained populated.

| Route | Wall (s) | CPU (s) | Peak RSS (KiB) | I/O in / out |
| --- | ---: | ---: | ---: | ---: |
| Plain, clean | 0.16 | 0.22 | 44,028 | 0 / 4,904 |
| Fresh Gust client and worker | 0.59 | 0.62 | 22,888 | 5,984 / 59,608 |
| Native Hare cache intact under Gust | 0.02 | 0.01 | 11,380 | 0 / 168 |
| Clean Hare cache, warm Gust client | 0.10 | 0.15 | 16,420 | 0 / 6,640 |
| Fresh Gust client, local | 0.16 | 0.27 | 44,280 | 0 / 10,504 |
| Plain after exported constant edit | 0.16 | 0.22 | 44,320 | 0 / 4,840 |
| Gust after edit, retained worker | 0.13 | 0.21 | 16,880 | 552 / 7,056 |

All 12 compiler stages ran on the fresh worker. The median action traffic was 450,399 wire bytes in both directions, plus 2,143,529 wire bytes for the tool upload, excluding bootstrap. The native no-op started zero compilers. Clean replay hit 12 client records and contacted no workers. Editing a leaf constant invalidated the leaf, its direct importer and the top module. The checker also compared runtime behavior, compiler diagnostics, exit status, explicit selection, bypass and worker loss.

Clean replay was 1.6× as fast as plain with 32% less CPU and 63% lower peak RSS. Filesystem output increased 35%. The cold worker route took 3.7× as long as plain. These figures fall short of 10,000× speed and 99% resource savings. A new compilation still runs the real compiler. A hit still verifies inputs and restores checked outputs. No live Sortie result is implied.
