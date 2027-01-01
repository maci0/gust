---
kind: report
topic: toolchain fingerprint cost
audience: contributors
date: 2027-01-01
---

# Comparing Go and Zig toolchain fingerprints

**Keep toolchain fingerprinting in the Go coordinator.** A portable Zig helper saved only 0.23 ms/warm lookup (after process launch) while costing +421 ms on full rehashes (narrowed to +5.93 ms with SHA+AVX2, which portable builds cannot assume). Unlike the [compiler shim](shim.md), each required fingerprint runs once per build.

## Results

Linux x86-64 workstation, Go 1.27.5 (`GOAMD64=v1`), Zig 0.17.1 (`-Osafe`, `x86_64-linux-musl`), 1,154 files (225,942,955 B), 120 warm / 24 full samples (ms, P50 / nearest-rank P95):

| Build | Warm P50 / P95 | Warm + launch P50 | Full P50 / P95 | Full + launch P50 | Full MiB/s |
| --- | ---: | ---: | ---: | ---: | ---: |
| Go default | 2.973 / 3.360 | 3.993 | 125.689 / 130.189 | 126.945 | 1,714 |
| Go (SHA+AVX2 masked) | 3.278 / 3.647 | 4.300 | 643.389 / 670.295 | 644.575 | 335 |
| Zig baseline | 2.310 / 2.614 | 2.742 | 546.599 / 572.369 | 547.133 | 394 |
| Zig SHA+AVX2 | 2.031 / 2.324 | 2.461 | 130.901 / 137.821 | 131.619 | 1,646 |

Two repeat runs on distro Go 1.27.5 confirmed ordering: portable Zig saved 0.21–0.40 ms warm but lost 417–430 ms on rehashes (warm OS page cache).

## Reproduce

[scripts/toolbench/main.go](../../scripts/toolbench/main.go) rotates [fingerprint.go](../../internal/zig/fingerprint.go) and [fingerprint.zig](../../scripts/toolbench/fingerprint.zig) with identical walk order, exclusions, metadata and atomic publication. It verifies keys, digests and warm shortcuts (`-json` dumps ns). Both used 128 KiB buffers in the original comparison. The current Go implementation [reads ahead](../designs/hot-path.md#cold-toolchain-fingerprints) on large compilers.

```sh
GOTOOLCHAIN=go1.27.5 GOAMD64=v1 scripts/headless.sh go run ./scripts/toolbench -walk 120 -hash 24
GUST_TEST_ZIG=zig scripts/headless.sh go test -race -count=1 ./scripts/toolbench
```

## Cold fingerprints after 0.10.1

Compared with 0.10.1, [7b64e3a](https://github.com/ywy50/gust/commit/7b64e3a) cut fresh fingerprints by 17% for pure Zig and 33% for both identities together. The [checks](../../internal/zig/fingerprint_snapshot_test.go) independently encode the old metadata and content streams, reject changes during hashing and verify fallback when the compiler state cannot be reused.

### Fingerprint costs

Linux x86-64, Ryzen 9 7950X, Go 1.27.5, Zig 0.17.1, `GOMAXPROCS=4`, 5 GiB per check, tmpfs stores and warm OS page cache. Five alternating runs per build, five lookups per run. Wall p50 and nearest-rank p95 use the five run averages. Bytes and allocations are medians per lookup. The [benchmark](../../internal/zig/bench_test.go) keeps discovery warm and deletes only the fingerprints for fresh samples.

| Lookup | Wall p50 / p95 ms before → after | Heap bytes before → after | Allocations before → after |
| --- | ---: | ---: | ---: |
| Pure fresh | 122.02 / 150.94 → 100.79 / 102.42 | 2,413,300 → 2,506,502 | 37,470 → 24,654 |
| Pure warm | 1.71 / 2.15 → 1.07 / 1.16 | 1,061,288 → 734,676 | 18,239 → 8,946 |
| Both fresh | 482.09 / 503.49 → 321.64 / 333.79 | 49,962,926 → 37,156,656 | 664,259 → 412,612 |
| Both warm | 27.72 / 31.21 → 15.97 / 20.58 | 23,241,312 → 13,195,278 | 321,913 → 144,410 |

The larger read buffer and descriptor checks raised heap bytes 3.9% on a fresh pure lookup. Both fresh lookups together used 25.6% less heap. Rebuild the baseline with the same benchmark added to 0.10.1 and alternate runs.

```sh
mkdir -p .scratch
base=$(mktemp -d .scratch/base.XXXXXX)
git archive v0.10.1 | tar -x -C "$base"
cp internal/zig/bench_test.go "$base/internal/zig/"
scripts/headless.sh go test -C "$base" -c -o "$PWD/.scratch/old.test" ./internal/zig
scripts/headless.sh go test -c -o .scratch/new.test ./internal/zig
for build in old new new old old new new old old new; do
    scripts/headless.sh env GUST_TEST_ZIG=zig GOMAXPROCS=4 ".scratch/$build.test" -test.run '^$' -test.bench '^BenchmarkBuildFingerprints$' -test.benchtime=5x -test.benchmem || exit 1
done
```

### Complete C object

The [rotated C object comparison](../cookbook/performance.md#3-compare-complete-builds) uses `x86_64-linux-musl`, stripped release-small output and a populated Zig global cache. Each round starts with a fresh project and Gust store. The clean phase deletes project outputs and the Zig project cache. Both Gust versions must compile locally on cold and edit, hit on warm and clean, agree on keys and match plain Zig's bytes. No workers or network transfers. Pairs below show 0.10.1 → candidate, 12 rounds on 0.17.1 and six on 0.16.0. CPU and peak single-process RSS are medians.

| Zig | Phase | Plain wall p50 / p95 ms | Gust wall p50 / p95 ms | Gust CPU ms | Gust RSS KiB |
| --- | --- | ---: | ---: | ---: | ---: |
| 0.17.1 | Cold | 18.2 / 20.8 | 484.1 / 512.8 → 337.0 / 369.5 | 586.7 → 449.9 | 64,324 → 64,324 |
| | Warm | 7.5 / 8.5 | 29.6 / 32.9 → 18.6 / 22.4 | 75.6 → 59.4 | 25,046 → 22,814 |
| | Clean | 7.1 / 8.6 | 30.1 / 33.1 → 18.7 / 23.1 | 77.5 → 58.6 | 24,786 → 22,686 |
| | Edit | 17.6 / 22.4 | 47.9 / 53.2 → 38.3 / 43.8 | 95.5 → 81.4 | 64,324 → 64,068 |
| 0.16.0 | Cold | 18.1 / 20.6 | 468.4 / 473.5 → 338.8 / 342.9 | 568.3 → 454.5 | 64,808 → 64,680 |
| | Warm | 7.2 / 9.0 | 31.6 / 36.0 → 19.5 / 21.0 | 82.5 → 62.9 | 26,920 → 22,484 |
| | Clean | 7.4 / 8.2 | 31.9 / 32.5 → 19.5 / 21.2 | 81.6 → 62.5 | 26,014 → 23,088 |
| | Edit | 17.7 / 21.2 | 50.6 / 52.7 → 38.1 / 40.7 | 101.8 → 80.2 | 64,712 → 64,808 |

Cold 0.17.1 improved 1.44× and used 23.3% less CPU. Plain Zig won every phase on this tiny object. Median block reads and writes were zero for Gust. Plain Zig recorded up to 16 KiB read and 38 KiB written in the phase medians. For the second compiler use `GUST_TEST_ZIG=zig16` and `-benchtime=6x`.

### Four-program Zig graph

[Routebench](../../scripts/routebench/main.go) rotated three fresh debug builds per route on Zig 0.17.1 with four jobs, then ran each repeated phase three times per round. It checks the first program's output and exact compile counts with fresh source values. All Gust routes stayed local, hit four times for warm and clean and recompiled one edit without retries. The global Zig cache remained populated. Median block writes were zero on tmpfs.

| Phase | Plain wall p50 / p95 ms | Gust wall p50 / p95 ms | Gust CPU ms | Gust RSS KiB |
| --- | ---: | ---: | ---: | ---: |
| Cold | 842.1 / 853.9 | 1,007.7 / 1,023.4 → 958.2 / 1,013.5 | 3,938.2 → 3,876.1 | 211,384 → 211,480 |
| Warm | 13.0 / 13.6 | 8.3 / 8.5 → 7.9 / 9.5 | 15.2 → 15.4 | 14,300 → 14,700 |
| Clean | 850.4 / 887.8 | 63.1 / 64.5 → 63.5 / 66.8 | 117.5 → 118.9 | 14,488 → 14,456 |
| Edit | 252.3 / 300.9 | 260.6 / 266.1 → 263.5 / 297.8 | 635.2 → 652.9 | 168,312 → 165,444 |

Fresh wall time improved 4.9%. Clean and edit medians regressed 0.6% and 1.1%. Warm p95 and repeated-phase CPU rose. These small samples share a host with other workloads. Repeat the graph and warm [key and byte comparisons](../cookbook/performance.md#3-compare-complete-builds) with the same binaries.

```sh
scripts/headless.sh env GOMAXPROCS=4 go run ./scripts/routebench --routes plain-4,none-4@old,none-4 --parts 4 --rounds 3 --repeat 3 --baseline .scratch/gust-v0101
for compiler in zig zig16; do
    scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py .scratch/gust-v0101 bin/gust --zig "$compiler" --samples 40 || exit 1
done
```

In 40 alternating warm pairs per workload, both binaries agreed on every key and all output bytes.

| Zig | Workload | Wall p50 / p95 ms before → after | Faster pairs |
| --- | --- | ---: | ---: |
| 0.17.1 | Four programs | 9.72 / 10.67 → 8.93 / 9.78 | 35/40 |
| | One object | 5.02 / 6.00 → 4.17 / 5.56 | 37/40 |
| 0.16.0 | Four programs | 27.67 / 29.91 → 26.80 / 32.51 | 25/40 |
| | One object | 5.26 / 6.18 → 4.41 / 5.46 | 38/40 |

The 10,000× speed and 99% resource goals remain open. Fresh compilations still run the real compiler. Cache hits still check inputs and restore verified outputs.
