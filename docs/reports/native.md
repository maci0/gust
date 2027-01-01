---
kind: report
topic: Zig native CPU detection and startup time
audience: contributors
date: 2027-01-01
---

# Detect the native CPU during Zig startup

## First object with empty compiler and Gust caches

On Linux x86-64 the [compact helper](../../internal/zig/native_linux.zig) reduced the time to produce the first native object **13.2× on Zig 0.17.1** and **12.0× on Zig 0.16.0** compared with Gust 0.10.1. Both Gust versions spent more time than plain Zig on the first object. The advantage over plain Zig came on replay. A new compile still runs Zig, and a hit still verifies inputs and restores checked output.

| Zig | Route | First ms | CPU ms | Peak KiB | Replay ms | Replay CPU ms | Replay peak KiB |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 0.17.1 | Plain | 82.62 | 554.0 | 176,766 | 22.32 | 77.75 | 106,270 |
| 0.17.1 | Gust 0.10.1 | 2,401 | 3,458 | 354,894 | 4.49 | 12.45 | 20,340 |
| 0.17.1 | Compact probe | 182.3 | 848.8 | 183,790 | 4.46 | 11.82 | 20,144 |
| 0.16.0 | Plain | 89.07 | 592.5 | 171,476 | 31.11 | 84.30 | 102,778 |
| 0.16.0 | Gust 0.10.1 | 2,186 | 3,265 | 332,000 | 5.29 | 15.51 | 20,372 |
| 0.16.0 | Compact probe | 182.3 | 891.3 | 174,446 | 5.05 | 14.69 | 20,366 |

Medians of six rotated rounds per compiler on a shared Ryzen 9 7950X, Go 1.27.5, `GOMAXPROCS=4`, Linux tmpfs. The [benchmark](../cookbook/performance.md#first-object-with-empty-compiler-and-gust-caches) built a stripped release object and checked byte equality, identical action keys and local compile then hit traces. The replay removed the emitted object and kept both caches. CPU sums user and system time across descendants. Peak is the largest process RSS. Block writes and network traffic were zero.

First-build CPU fell 75.5% and 72.7% respectively. Peak RSS fell 48.2% and 47.5%. These gains fall short of 10,000× speed and 99% resource savings. They depend on an empty Zig global cache. With an existing global cache, Zig can already reuse the runtime helper. Linux discovery memoization skips both versions of the helper on unchanged builds.

In a separate [warm check](../cookbook/verification.md) of 20 alternating pairs, the build graph medians were 9.44 → 9.27 ms on 0.17.1 and 29.13 → 28.65 ms on 0.16.0. Object medians were 5.16 → 4.91 ms and 5.71 → 5.46 ms. Object p95 increased from 5.80 to 6.21 ms and 6.43 to 6.54 ms. Other jobs shared the host, and the warm path skips the changed helper. These samples verify unchanged action keys, hits and output bytes without establishing a warm speedup.

The [probe tests](../../internal/zig/native_test.go) also run the compiled helper with a read-only standard error descriptor. The rejected report must give exit status 1. A separate fixture simulates a compiler rejecting the new flags and verifies that the original query still resolves the target.

## Earlier parallel query measurements

Starting [native.zig](../../internal/zig/native.zig) alongside `zig env` for direct `zig` ELF/Mach-O binaries cut warm `gust zig build-obj` from 11.4–11.5 ms to **~8.6 ms** on Linux x86-64 (smaller gain on Zig 0.17.1 build graphs because runner discovery still follows `zig env`).

## Behavior & rejected alternative

[native.go](../../internal/zig/native.go) uses the selected compiler on a discovery miss. Launchers and relative overrides keep sequential order. A mismatched compiler path forces a new query after `zig env`. Embedding a runtime CPU detector in the Zig shim bloated the Linux x86-64 payload from 277,824 to 734,784 B and pinned 0.17.1 CPU tables, so it was rejected.

## Measurements

Baseline `6232183` vs candidate (Go 1.27.5, Zig 0.17.1 shim, Ryzen 9 7950X, 80 alternating warm pairs via [compare-builds.py](../../scripts/compare-builds.py); archived in [native-0.17.1.json](native-0.17.1.json) and [native-0.16.0.json](native-0.16.0.json); ms):

| Zig | Workload | Before med / p95 | After med / p95 | Paired saving | Faster |
| --- | --- | ---: | ---: | ---: | ---: |
| 0.17.1 | 4 executables (`-j4`) | 16.960 / 19.000 | 16.290 / 19.908 | 0.532 | 49/80 |
| 0.17.1 | 1 object | 11.404 / 13.671 | 8.603 / 9.704 | 2.669 | 79/80 |
| 0.16.0 | 4 executables (`-j4`) | 32.394 / 34.126 | 29.573 / 31.617 | 2.730 | 78/80 |
| 0.16.0 | 1 object | 11.523 / 12.722 | 8.552 / 9.223 | 2.899 | 80/80 |

Isolated `BenchmarkPreflight/target` ([bench_test.go](../../internal/zig/bench_test.go), median of 6×80 alternating batches): 8.469→5.117 ms (0.17.1) and 9.013→5.868 ms (0.16.0). Single host, warm caches only.

## Reproduce

```sh
scripts/headless.sh env GUST_TEST_ZIG=zig go test -race -count=1 ./internal/zig
scripts/headless.sh env GUST_TEST_ZIG=zig16 go test -race -count=1 ./internal/zig
mkdir -p .scratch && work=$(mktemp -d "$PWD/.scratch/native.XXXXXXXX") && mkdir "$work/before"
git archive 6232183 | tar -x -C "$work/before"
(cd "$work/before" && scripts/headless.sh env GUST_BUILD_SHIM=on scripts/build.sh "$work/baseline")
scripts/headless.sh env GUST_BUILD_SHIM=on scripts/build.sh "$work/candidate"
for compiler in zig zig16; do
    scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py "$work/baseline" "$work/candidate" --zig "$compiler" --samples 80 --out "$work/$compiler.json"
done
```

For isolated discovery (`BenchmarkPreflight/target`): build `baseline.test` and `candidate.test` with `go test -c ./internal/zig` and run 6 alternating `80x` batches per compiler.
