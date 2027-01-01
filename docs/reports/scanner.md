---
kind: report
topic: Zig source scanner speed
audience: contributors
date: 2026-12-31
---

# Scan Zig sources with SIMD

Go 1.27 AVX2 SIMD scanning sped up Zig source scanning **~42×** (from ~21× slower than SHA-256 to ~0.5× SHA-256, which took 6.4 ms on the same bytes):

| Scanner | Median | Throughput |
| --- | ---: | ---: |
| Original byte-by-byte | 131.4 ms | 131 MB/s |
| Lookup table | 5.1 ms | 3,365 MB/s |
| SIMD (AVX2) | 3.1 ms | 5,573 MB/s |

Input: all `.zig` files in Zig 0.17.1 stdlib (~17.2 MB in RAM); median of 3×10 passes, single thread, Ryzen 9 7950X, Go 1.27.5; identical memory use. Saves ~7 ms CPU per 1 MB scanned per action (microbenchmark, not full build). ARM64 and pre-AVX2 x86-64 use the table ([ADR 0004](../decisions/0004-simd-scanner.md)).

## Correctness & reproduce

[scan_test.go](../../internal/zig/scan_test.go) verified equivalence against the original loop with and without `GOEXPERIMENT=simd` under `-race` across every token/position up to 129 B, all 256 byte values, 50,000 seeded inputs, the entire Zig stdlib, and 884,243 fuzz inputs (21 s):

```sh
scripts/headless.sh env GOEXPERIMENT=simd GUST_TEST_ZIG=zig go test -run '^$' -bench Scanner -count 3 -benchtime 10x ./internal/zig
scripts/headless.sh env GOEXPERIMENT= GUST_TEST_ZIG=zig go test -run '^$' -bench Scanner -count 3 -benchtime 10x ./internal/zig
```
