---
kind: report
topic: Zig native CPU detection and startup time
audience: contributors
date: 2026-12-31
---

# Detect the native CPU during Zig startup

Gust now starts its [native CPU query](../../internal/zig/native.zig) alongside `zig env` when it can identify a direct compiler invocation. On a Linux x86-64 workstation, the median warm `gust zig build-obj` took about **8.6 ms**, down from 11.4–11.5 ms. The full build graph saved less on Zig 0.17.1, where preparing the build runner still follows `zig env`.

## What stays the same

The selected Zig compiler runs the query on every invocation. Its standard library serializes the target triple, CPU model and individual feature additions and subtractions. Gust can reuse the compiled probe through Zig's own cache. It never stores a previous CPU answer for a future build.

The [launcher](../../internal/zig/native.go) resolves the compiler path and checks for an ELF or Mach-O executable named `zig`. Scripts and relative library or global cache overrides use the original sequence. If the compiler reported by `zig env` differs, Gust discards the early result and queries the reported executable with the resolved paths. If the triple differs, Gust declines the accelerated build. The probe source and the Zig 0.16 runner copy are checked against their expected bytes in the private cache.

An experimental detector inside the shared shim could resolve the CPU at runtime, but increased the Linux x86-64 payload from 277,824 to 734,784 bytes. A shim built with Zig 0.17.1 also carries that version's CPU definitions. The selected compiler already supplies the definitions for both supported releases.

## Measurements

The baseline was commit `6232183`. Both builds used Go 1.27.5 with a Zig 0.17.1 shim on an AMD Ryzen 9 7950X. All runs used the local machine. The [paired comparison](../../scripts/compare-builds.py) alternated order for 80 pairs per workload and compiler. It timed launching Gust through process exit, then checked the action keys, artifact digests and trace. Every timed action had to hit the client cache. The graph built four independent executables with four jobs. The direct command requested one object.

The paired samples are archived for [Zig 0.17.1](native-0.17.1.json) and [Zig 0.16.0](native-0.16.0.json). All times below are milliseconds. Each median and 95th percentile describes one executable. The paired saving is the median of the individual before-minus-after differences.

| Zig | Warm workload | Before median | After median | Before P95 | After P95 | Paired saving | Faster pairs |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 0.17.1 | Four executables | 16.960 | 16.290 | 19.000 | 19.908 | 0.532 | 49/80 |
| 0.17.1 | One object | 11.404 | 8.603 | 13.671 | 9.704 | 2.669 | 79/80 |
| 0.16.0 | Four executables | 32.394 | 29.573 | 34.126 | 31.617 | 2.730 | 78/80 |
| 0.16.0 | One object | 11.523 | 8.552 | 12.722 | 9.223 | 2.899 | 80/80 |

The Zig 0.17.1 graph showed a small median gain and a slower 95th percentile. These observations cover one host and warmed caches. A cold compiler cache, another CPU or concurrent workloads can change the outcome.

The [discovery benchmark](../../internal/zig/bench_test.go) isolates `zig env` and the native target query. The median of six batch means, each covering 80 calls, fell from 8.469 to 5.117 ms on Zig 0.17.1 and from 9.013 to 5.868 ms on Zig 0.16.0. Each round alternated which executable ran first. The benchmark excludes the separate fingerprint walk and runner preparation.

## Reproduce

From the repository root, run the [deterministic checks](../../internal/zig/native_test.go) with each installed compiler. They compare target and CPU output byte for byte with the original command. A pipe between fixture processes proves that the checks overlap without using a speed threshold.

```sh
scripts/headless.sh env GUST_TEST_ZIG=zig go test -race -count=1 ./internal/zig
scripts/headless.sh env GUST_TEST_ZIG=zig16 go test -race -count=1 ./internal/zig
```

Keep the next commands in the same shell. Prepare the baseline from the local Git history and build both executables with the embedded shim.

```sh
mkdir -p .scratch
work=$(mktemp -d "$PWD/.scratch/native.XXXXXXXX")
mkdir "$work/before"
git archive 6232183 | tar -x -C "$work/before"
(cd "$work/before" && scripts/headless.sh env GUST_BUILD_SHIM=on scripts/build.sh "$work/baseline")
scripts/headless.sh env GUST_BUILD_SHIM=on scripts/build.sh "$work/candidate"
```

Compare warm builds and save all paired samples in the new directory.

```sh
for compiler in zig zig16
do
    scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py "$work/baseline" "$work/candidate" --zig "$compiler" --samples 80 --out "$work/$compiler.json"
done
```

To measure discovery alone, build the two benchmark binaries and run six alternating batches per compiler.

```sh
(cd "$work/before" && scripts/headless.sh go test -c -o "$work/baseline.test" ./internal/zig)
scripts/headless.sh go test -c -o "$work/candidate.test" ./internal/zig
for compiler in zig zig16
do
    for version in baseline candidate candidate baseline baseline candidate candidate baseline baseline candidate candidate baseline
    do
        echo "$compiler $version"
        scripts/headless.sh env GUST_TEST_ZIG="$compiler" "$work/$version.test" -test.run='^$' -test.bench='^BenchmarkPreflight/target$' -test.benchtime=80x
    done
done
```
