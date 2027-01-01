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

To include compiler launches and worker recovery in the [changed-block check](../cookbook/verification.md#review-test-coverage), combine a fresh profile with counters from an instrumented driver. Set `BASE` to the same comparison ref for both checks.

```sh
make coverage
make build
scripts/headless.sh bash scripts/harecheck/coverage.sh bin/gust .scratch/coverage.out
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

Clean replay was 1.6× as fast as plain with 32% less CPU and 63% lower peak RSS. Filesystem output increased 35%. The cold worker route took 3.7× as long as plain. These figures fall short of 10,000× speed and 99% resource savings. A new compilation still runs the real compiler. A hit still verifies inputs and restores checked outputs.

## Public project on four Sortie workers

Built upstream [Hare 0.26.3's parsechk](https://git.sr.ht/~sircmpwn/hare/tree/0.26.3/item/cmd/parsechk) with its 31 modules. First an isolated offline worker compiled all 62 actions. Then `hare build -j4 -R` on the same client used four assigned workers with one slot apiece, a fresh client store and retained worker caches. All intermediate and final bytes matched the plain build. The warm native cache started zero compiler actions and clean client replay hit all 62 records.

| Worker | Actions | Compiled | Worker hits |
| --- | ---: | ---: | ---: |
| gust-1 | 20 | 19 | 1 |
| gust-2 | 17 | 17 | 0 |
| gust-3 | 10 | 10 | 0 |
| gust-4 | 15 | 15 | 0 |

| Route | Wall (s) | Client CPU (s) | Client peak RSS (KiB) |
| --- | ---: | ---: | ---: |
| Plain | 1.08 | 2.13 | 62,644 |
| Forced remote | 30.42 | 1.39 | 30,668 |
| Native no-op | 0.10 | 0.08 | 11,780 |
| Clean client replay | 0.34 | 0.68 | 18,140 |

One run per case. Client replay was 3.18× faster with 68% less client CPU. Forced distribution took 28.2× as long as plain, moving 3,022,299 action wire bytes plus 503,578 tool upload bytes, excluding bootstrap. Worker CPU, memory and bootstrap traffic were unmeasured. No evidence here meets either overall performance target.

To reproduce the public check, unpack the verified source archive and pass its command directory to the offline fixture.

```sh
mkdir -p .scratch
curl -qfsSL --max-time 25 https://git.sr.ht/~sircmpwn/hare/archive/0.26.3.tar.gz -o .scratch/hare.tar.gz
echo 'dcf1d7153df834715fd9a18cfc5fabf2eb2076db9c46833668d57f2622f8eb19  .scratch/hare.tar.gz' | sha256sum -c -
tar -C .scratch -xzf .scratch/hare.tar.gz
make harecheck HARE_PROJECT=.scratch/hare-0.26.3/cmd/parsechk
```

Only with a current allocation, set `GUST_CONFIG` to the assigned worker file. The live check requires a fresh compilation on every selected worker. If all outputs are already cached, choose a different valid `SOURCE_DATE_EPOCH` for a distinct key. Leave shared worker caches intact.

```sh
scripts/headless.sh bash scripts/harecheck/check.sh --live bin/gust .scratch/hare-0.26.3/cmd/parsechk
```
