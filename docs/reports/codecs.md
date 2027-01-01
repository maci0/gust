---
kind: report
topic: File verification and compression
audience: contributors, operators
date: 2026-12-30
---

# File verification and compression

**Keep file verification and gzip in Go for these workloads.** Hashing an 11.45 MB debug object took 5.81 ms in Go vs 28.06 ms in baseline Zig and 6.66 ms in Zig with hardware SHA+AVX2. Go also won compression on large files, and writer reuse cut small-file gzip from 37.88 to 13.55 µs.

## Measured costs

Median / p90 microseconds per file (including fresh read for hashing), verified byte-for-byte:

| Input | Bytes | Hash N | Gzip N |
| --- | ---: | ---: | ---: |
| Stripped Gust executable | 4,964,512 | 7 | 7 |
| `north.o` with debug info | 11,445,824 | 3 | 3 |
| `shim.zig` | 2,945 | 4,096 | 128 |
| Zig stdlib `Build.zig` | 105,333 | 319 | 128 |

### Read and verify with SHA-256

| Input | Go | Zig baseline | Zig SHA+AVX2 |
| --- | ---: | ---: | ---: |
| Gust | 2,295 / 2,593 | 12,211 / 12,909 | 2,893 / 3,063 |
| `north.o` | 5,814 / 6,072 | 28,060 / 29,210 | 6,656 / 6,847 |
| `shim.zig` | 6.46 / 6.55 | 13.89 / 14.28 | 8.27 / 8.49 |
| `Build.zig` | 52.4 / 55.9 | 270.7 / 280.7 | 75.8 / 76.9 |

### Encode one gzip member

| Input | Go | Go writer reset | Zig baseline | Zig SHA+AVX2 |
| --- | ---: | ---: | ---: | ---: |
| Gust | 22,315 / 23,048 | 22,212 / 22,833 | 61,813 / 64,246 | 62,175 / 64,485 |
| `north.o` | 28,229 / 28,779 | 28,356 / 28,655 | 90,989 / 96,705 | 90,636 / 94,089 |
| `shim.zig` | 37.88 / 39.71 | 13.55 / 14.75 | 33.67 / 34.27 | 31.05 / 31.46 |
| `Build.zig` | 320.2 / 342.1 | 277.6 / 281.6 | 858.0 / 872.5 | 853.5 / 872.4 |

## Estimated transfer time

Serial model at **100 Mbit/s** (`encode + wire + Go decode`, excluding SSH framing, RTT, storage, and pipelining; gzip sizes unchanged by Go writer reuse or Zig CPU flags):

| Input | Go bytes | Zig bytes | Raw ms | Go ms | Zig ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| Gust | 2,420,676 | 2,270,710 | 397.2 | 236.0 | 265.9 |
| `north.o` | 2,408,171 | 2,379,092 | 915.7 | 244.7 | 306.1 |
| `shim.zig` | 1,221 | 1,152 | 0.236 | 0.153 | 0.144 |
| `Build.zig` | 28,983 | 28,355 | 8.43 | 2.93 | 3.44 |

For `north.o`, Zig saved 29,079 B at +63.69 ms encode+decode (breakeven <3.65 Mbit/s; Gust binary breakeven <28.7 Mbit/s). Go writer reuse cut `shim.zig` at 100 Mbit/s to 0.128 ms.

## Method & limits

[scripts/codecbench/main.go](../../scripts/codecbench/main.go) invokes the matched [enginebench binaries](../../scripts/enginebench/CONTRACT.md) on one logical CPU of a Ryzen 9 7950X (Linux x86-64, Go 1.27.5 `GOMAXPROCS=1`, Zig 0.17.1 `-Osafe` `baseline` vs `baseline+sha+avx2`). Per file/op: 1 warmup + 16 rotated pairs of `1` vs `N+1` iterations (`(T_{N+1}-T_1)/N` amortizes startup; negative deltas kept; zero/negative medians fail). Fastest stdlib gzip; SHA-256 and exact round-trip decode verified. Isolates CPU/memory from disk I/O, SSH, and network.

## Reproduce

```sh
make engines
scripts/headless.sh env GOMAXPROCS=1 taskset -c 7 go run ./scripts/codecbench --samples 16 --mib 32 --go-reuse --zig-tuned bin/engine-zig-tuned
scripts/headless.sh go run ./scripts/codecbench --samples 16 --mib 32 --go-reuse
```

Options: `--json`, `--mbps`, or custom file arguments. Debug paths and Gust revisions can alter exact object sizes.
