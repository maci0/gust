---
kind: report
topic: implementation language and performance
audience: users, contributors
date: 2026-12-30
---

# Where Go and Zig save time

**Use Zig for the per-action shim and Go for the coordinator and workers** ([ADR 0002](../decisions/0002-implementation.md), [shim.md](shim.md)). Replacing only the shim cut 32 small client hits from 23.9 to 9.4 ms across four VMs, while 4 real compiles barely moved (64.6→64.4 ms).

## Read the measurements

All 8 combinations of `(shim, coordinator, worker)` ∈ `{G, Z}³` compiled with Zig 0.17.1 under matched stdlib-only experimental engines (4 slots; small objects 76,480 B; 4 large debug objects ~41.2 MB). Cells show median-of-4-VM medians (ms, launch to exit). Among all 8, `ZGZ` had lowest portable client hits (8.5 ms small, 21.9 ms large) and `ZZG` had lowest tuned large compiles (693.4 ms); worker differences on client hits reflect eager fixture process startup.

### Portable builds on four Sortie machines

| Batch | Go only (`GGG`) | Mixed (`ZGG`) | Zig only (`ZZZ`) |
| --- | ---: | ---: | ---: |
| 32 small client hits | 23.9 | **9.4** | 9.9 |
| 32 small worker hits | 26.7 | **12.6** | 13.1 |
| 31 small client hits + 1 compile | 69.0 | **52.8** | 54.2 |
| 4 small compiles | 64.6 | 64.4 | **61.2** |
| 4 large client hits | 25.0 | **23.0** | 49.3 |
| 4 large worker hits | 53.4 | **52.7** | 99.4 |
| 3 large client hits + 1 compile | 335.3 | **331.8** | 403.1 |
| 4 large compiles | 704.7 | **702.1** | 762.2 |

Workstation (32 threads) matched the pattern: 32 small client hits 14.8 / 6.3 / 6.7 ms; 4 large worker hits 32.4 / 30.9 / 64.2 ms; real Gust 64 cached objects at `-j4` took [61.4 vs 45.6 ms](shim.md#workstation-results) (tiny 4-binary project was faster with plain Zig).

### Isolate each role

Paired single-role deltas `100 × (1 − Zig/Go)` across all 8 designs and 4 VMs (positive = Zig faster):

| Role switched Go→Zig | Observed effect on 4 VMs |
| --- | --- |
| Shim | −60.3% small client hits (58.5–61.1%), −51.8% worker hits, −22.9% partial rebuild, −2.6% 4 small compiles |
| Coordinator | −2.6% small worker hits, +40.1% large worker hits |
| Worker | +4.7% small worker hits, +45.5% large worker hits |

For 32 small client hits, launch→ready took 2.3 / 2.3 / 1.5 ms and ready→exit took 21.5 / 7.1 / 8.2 ms.

### CPU feature selection can reverse the result

Enabling hardware SHA+AVX2 on the Zig coordinator/worker (Go already dispatches at runtime; shim/target unchanged):

| Batch (tuned Zig) | Go only | Mixed | Zig only |
| --- | ---: | ---: | ---: |
| 32 small client hits | 25.8 | 10.5 | **7.5** |
| 32 small worker hits | 30.6 | 14.2 | **9.7** |
| 4 large client hits | 24.0 | 22.4 | **19.7** |
| 4 large worker hits | 51.6 | 50.5 | **39.1** |
| 4 large compiles | 712.7 | 706.9 | **702.2** |

Tuned Zig saved 13.8% (coordinator) and 7.1% (worker) on large worker hits (see [toolchain.md](toolchain.md), [codecs.md](codecs.md)). Stripped x86-64 test engine sizes: 421,608 B (portable Zig) vs 2,936,992 B (Go); deployed Zig shim: 266,048 B.

## Method & coverage

[enginebench/run.go](../../scripts/enginebench/run.go) + [CONTRACT.md](../../scripts/enginebench/CONTRACT.md) logged 8,448 batches in [engine-data.csv](engine-data.csv) across 5 Linux x86-64 hosts (4×4-core VMs: 16 small/8 large rounds; 32-thread workstation: 24/12 rounds; 152,064 shim calls, 93,632 client hits, 47,872 worker hits, 10,560 compiles; Go 1.27.5 & Zig 0.17.1 `-Osafe`). Verified counts, bytes, Zig protocol replies, cache digests, and exact exported machine code (never executed; missing fallback fails accidental retries). Excludes production dependency scans, toolchain negotiation, and output installation ([fleet.md](../cookbook/fleet.md)).

## Cross-machine comparisons

256 batches across 4 persistent live Sortie streams (8 batches × 4 small objects; uncompressed; excludes bootstrap/gzip; [forward](engine-network.jsonl) vs [reversed](engine-network-reverse.jsonl) order):

| Batch | Go only | Mixed | Zig only |
| --- | ---: | ---: | ---: |
| Worker hits (forward / reversed) | 1,776 / 1,672 | 1,238 / 1,485 | 1,019 / 1,489 |
| Fresh compiles (forward / reversed) | 1,839 / 1,737 | 1,772 / 1,765 | 1,829 / 1,549 |

**No stable language winner over live links**—network variance outweighed engine differences.

**Production connection setup:** [handshake.json](handshake.json) (8 pairs of `gust workers check` on 4 VMs with warm worker binary) measured 4.473 s (0.3.0) vs 4.487 s (pipelined identity, 4/8 faster)—no consistent wall-time gain ([verification.md](../cookbook/verification.md#compare-worker-startup)).

## Reproduce

```sh
scripts/headless.sh go run ./scripts/enginesummary
scripts/headless.sh go run ./scripts/enginebench --analyze docs/reports/engine-network.jsonl
scripts/headless.sh go run ./scripts/enginebench --analyze docs/reports/engine-network-reverse.jsonl
make enginecheck
make enginebench
```

Full controlled/network suites on 4 enrolled SHA+AVX2 workers ([sortie.md](../cookbook/sortie.md)):

```sh
make engines && scripts/headless.sh bin/gust workers check
results=$(mktemp -d)
scripts/headless.sh scripts/enginebench/suite.sh --fleet "$results/controlled"
scripts/headless.sh scripts/enginebench/suite.sh --network "$results/network"
```

## Follow-up on the production coordinator

Overlapping host CPU query, toolchain verification, and runner lookup after `zig env` (verified via FIFO concurrency test; 80 alternating warm pairs via [compare-builds.py](../cookbook/verification.md#compare-two-gust-revisions), same Zig shim):

| Zig & warm workload | Sequential med | Parallel med | Parallel p95 | Faster |
| --- | ---: | ---: | ---: | ---: |
| [0.17.1](preflight-0.17.1.json), 4 executables | 25.054 ms | 16.314 ms | 17.455 ms | 80/80 |
| 0.17.1, 1 object | 13.803 ms | 10.281 ms | 12.032 ms | 79/80 |
| [0.16.0](preflight-0.16.0.json), 4 executables | 35.829 ms | 31.599 ms | 34.828 ms | 78/80 |
| 0.16.0, 1 object | 15.250 ms | 11.352 ms | 12.914 ms | 80/80 |
