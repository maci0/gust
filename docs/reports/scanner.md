---
kind: report
topic: Zig source scanner speed
audience: contributors
date: 2026-12-31
---

# Scan Zig sources with SIMD

Gust scans each Zig source for imports and embedded files before it can reuse a compilation. Skipping plain text with Go 1.27's vector instructions made that scan **about 42 times faster**.

| Scanner | Median time | Throughput |
| --- | ---: | ---: |
| Original, one byte at a time | 131.4 ms | 131 MB/s |
| Lookup table | 5.1 ms | 3,365 MB/s |
| SIMD with AVX2 | 3.1 ms | 5,573 MB/s |

The input is every `.zig` file in the standard library of Zig 0.17.1, about 17.2 MB. All files were in memory. Each row is the median of three batches of ten passes, on one thread of an AMD Ryzen 9 7950X with Go 1.27.5. Memory use is the same for all three.

Hashing the same files with SHA-256 took 6.4 ms in a separate prototype run. The scan used to cost about 21 times more than hashing. It now costs about half as much.

## What this means for a build

This measures one step, not a build. The saving grows with the amount of project source that each action reads, because every action scans its own inputs. A small example gains almost nothing. A project whose actions each read 1 MB of source should save roughly 7 ms of CPU time per action.

## Correctness

[Tests](../../internal/zig/scan_test.go) compare each version with the original scanner:

- every token at every position in inputs of up to 129 bytes
- all 256 byte values
- 50,000 generated inputs with a fixed seed
- all sources in the Zig standard library
- 884,243 fuzzed inputs in one 21-second run

They passed with and without the SIMD build, under the race detector.

## Limits

ARM64 and older x86-64 processors use the table. [Decision 0004](../decisions/0004-simd-scanner.md) explains why. The measurement covers one machine.

## Reproduce

```sh
scripts/headless.sh env GOEXPERIMENT=simd GUST_TEST_ZIG=zig go test -run '^$' -bench Scanner -count 3 -benchtime 10x ./internal/zig
```

Use an empty `GOEXPERIMENT` to measure the table.

```sh
scripts/headless.sh env GOEXPERIMENT= GUST_TEST_ZIG=zig go test -run '^$' -bench Scanner -count 3 -benchtime 10x ./internal/zig
```
