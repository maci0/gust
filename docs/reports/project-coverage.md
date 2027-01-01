---
kind: report
topic: generated Zig project coverage
audience: users, contributors
date: 2027-01-01
---

# What Gust still delegates to Zig

## Concatenated embeds

On 2027-01-01 the [generated graph](../cookbook/verification.md#generated-zig-projects) restored **14 of 14 actions** on both Zig 0.17.1 and 0.16.0. The previously delegated `computed` executable embeds `"café " ++ "data.txt"`. The [planner](../../internal/zig/source.go) now resolves that filename and checks the same input as the eight programs that embed it by a single literal. The earlier coverage figures below describe previous revisions.

Each first local build compiled all 14 actions. With four simulated workers, 12 actions compiled remotely and two on the client. Warm and clean builds restored all 14 without retries or passes. Changing `café data.txt` from `A` to `B` with the same file length changed nine keys. All nine affected programs recompiled locally or on workers as requested, and the other five actions hit. The [checker](../../scripts/projectcheck/outputs.go) confirmed the new exit value of 66 and compared all installed bytes and native exit values against plain Zig. No live workers were used.

### Clean rebuild comparison

One run each at `d266d59` and `1f2002d` on a shared Linux x86-64 machine with Go 1.27.5, embedded shim, `GOMAXPROCS=2`, two build jobs, seed 1, eight numbered programs and a 3 GiB headless limit. Zig's global cache was populated. The checker removed the project cache and installed files but retained Gust's store. The baseline had one pass and 13 hits. Times include the local build runner. No timing threshold applies.

| Zig | Route | Wall ms before → after | CPU ms before → after | Peak KiB before → after | Embed edit ms after |
| --- | --- | ---: | ---: | ---: | ---: |
| 0.17.1 | Local | 124 → 57 | 186 → 72 | 116,716 → 21,568 | 398 |
| 0.17.1 | Simulated workers | 113 → 50 | 196 → 70 | 120,632 → 21,532 | 451 |
| 0.16.0 | Local | 1,349 → 1,209 | 1,973 → 1,737 | 227,068 → 231,076 | 471 |
| 0.16.0 | Simulated workers | 1,386 → 1,250 | 2,052 → 1,803 | 227,768 → 231,632 | 491 |

Local clean rebuilds were 2.18× faster on Zig 0.17.1 and 1.12× faster on 0.16.0. CPU fell 61% and 12%. Peak memory rose on Zig 0.16.0. The shared host and single samples limit timing claims. These results remain short of 10,000× speed and 99% resource savings. A new compilation runs the real compiler. A cache hit verifies inputs and restores outputs.

The first full check flagged the missing roadmap milestone and a separate Go fixture binary mismatch while tracked files were changing. With the milestone recorded and the default Go test temporary directory, `GUST_TEST_ZIG=zig make check` passed on fixed revision `6440d36`. The full coverage run against `d266d59` exercised all 48 statements in changed blocks. Both Zig smoke checks and the Zig 0.16.0 package tests passed.

Run the [generated project](../cookbook/verification.md#generated-zig-projects) on each revision. Its checker expects the matching binary. Only the newer checker includes the embed edit.

```sh
export GOMAXPROCS=2
make projectcheck PROJECTCHECK_FLAGS="--jobs 2 --size 8"
scripts/headless.sh go run ./scripts/projectcheck --zig zig16 --jobs 2 --size 8
```

### Clean rebuild of 64 programs

On 2027-01-01, `5ec8a1b` restored **70 of 70 actions** in the larger graph, including the executable with a concatenated embed path. Changing the embedded data without changing its size rebuilt the 64 numbered programs and that executable. Five unaffected actions hit. All installed files and program exit values matched plain Zig. The [checker](../../scripts/projectcheck/coverage.go) also verified the failure, concurrency, cross-target and cache invalidation cases.

| Route | Cold build | Unchanged | Clean rebuild | Embed edit |
| --- | ---: | ---: | ---: | ---: |
| Plain Zig | 2,207 ms | 71 ms | 2,320 ms | 831 ms |
| Gust on the client | 2,544 ms | 35 ms | 73 ms | 883 ms |
| Gust with four simulated workers | 5,431 ms | 42 ms | 78 ms | 962 ms |

The cold worker build sent 68 actions to workers and compiled two locally. The edit sent 65 actions to workers. The clean rebuild used only the client cache on both Gust routes. **The cold runs and embed edits took longer than plain Zig.** These single samples show which work disappeared on a clean rebuild. They cannot predict speed on a live fleet.

Linux x86-64, Zig 0.17.1, Go 1.27.5, embedded shim, seed 1, 12 build jobs, populated Zig global cache, shared host. The race suite, Zig smoke and all eleven [reproducibility checks](../cookbook/reproducible-builds.md) also passed on this revision. Reproduce the graph comparison from the checkout root.

```sh
GOMAXPROCS=4 GUST_BUILD_SHIM=on make projectcheck PROJECTCHECK_FLAGS="--size 64 --jobs 12"
```

## After caching shared library consumers

On 2027-01-01 the [generated graph](../cookbook/verification.md#generated-zig-projects) restored **13 of 14** compiler actions (92.86%) on Zig 0.16.0 and 0.17.1, with eight programs, seed 1 and three jobs on Linux x86-64. Only the computed embed passed through. Both local builds and builds with four simulated workers matched every installed byte and program exit value from plain Zig. No live workers participated in this comparison.

The first worker build compiled 11 actions remotely and two on the client. Editing `dynamic.zig` sent the library back to a worker. The client relinked its consumer, which returned 16 instead of 15. The next build restored both from the client cache. The [route checker](../../scripts/projectcheck/coverage.go) verifies each action. The earlier counts and live results below predate this change.

### Direct versioned library link

On 2027-01-01, [the direct link fixture](../../internal/app/shared_object_test.go) compared the same stripped single-file executable with plain Zig, Gust at `891f1cb` and the new client cache. After one untimed build the fixture deleted the executable and project cache before each link. The global Zig cache and the route's Gust store stayed populated. Every executable matched plain Zig and each Gust trace showed the expected pass or hit.

Medians of three eight-link means on a Ryzen 9 7950X, Linux x86-64, Go 1.27.5, `GOMAXPROCS=3`, Zig `-j1`, 3 GiB headless limit, no workers. Other checks ran concurrently. Times include the entire process. Trace and output checks ran outside the timer.

| Zig | Route | Wall ms | CPU ms | Peak RSS KiB |
| --- | --- | ---: | ---: | ---: |
| 0.17.1 | Plain | 87.63 | 87.43 | 111296 |
| 0.17.1 | Previous Gust | 85.40 | 94.98 | 111135 |
| 0.17.1 | Client hit | 7.34 | 15.59 | 19678 |
| 0.16.0 | Plain | 80.87 | 80.47 | 107664 |
| 0.16.0 | Previous Gust | 88.51 | 97.23 | 107664 |
| 0.16.0 | Client hit | 6.37 | 14.25 | 16539 |

Compared with the previous Gust route, these restored links were 11.63× and 13.90× faster, used 83.6% and 85.3% less CPU and reduced peak RSS by 82.3% and 84.6%. This isolated action excludes project configuration and the library build. New links still run the compiler. A hit verifies inputs and restores checked outputs. The 10,000× and 99% targets remain open.

Reproduce from the checkout root with [both Zig versions](../cookbook/verification.md#shared-library-consumers). Build the previous revision in a temporary directory, then measure the current binary against it.

```sh
baseline=$(mktemp -d)
git archive 891f1cb | tar -x -C "$baseline"
make -C "$baseline" build REVISION="$(git rev-parse --short=12 891f1cb)"
make build
for compiler in zig zig16; do
    scripts/headless.sh env GOMAXPROCS=3 GUST_TEST_ZIG="$compiler" go test ./internal/app -run '^$' -bench '^BenchmarkSharedLink$' -benchtime=8x -count=3 -shared-baseline="$baseline/bin/gust" -shared-gust="$PWD/bin/gust"
done
```

## Original 0.10.0 results

**Two compiler actions passed through on every clean rebuild.** The trace identified `computed`, which constructs an `@embedFile` path, and `consumer`, which sets `-rpath` for the shared library. The C source and system library in `capp` compiled on the client and hit on rebuild.

| Numbered programs | Client hits | Pass-throughs | Share restored |
| ---: | ---: | ---: | ---: |
| 8 | 12 | 2 | 85.71% |
| 64 | 68 | 2 | 97.14% |
| 256 | 260 | 2 | 99.24% |

Each graph adds six actions to the numbered programs. The generator, two libraries and C executable are cacheable. The two pass-throughs stay constant as the graph grows. The [95% goal](../prds/0001-gust.md#measures-of-success) is met at 64 and 256. The default eight-program case remains below it. These percentages count compiler actions. They do not estimate the share of build time saved or predict coverage on public projects.

## Regression checks

The [checker](../../scripts/projectcheck/coverage.go) verifies individual trace events against the [edit sequence](../../scripts/projectcheck/phases.go) and reconciles them with the summary. With eight programs and workers enabled the expected results are as follows. On the local route add the remote column to local.

| Phase | Hits | Local | Remote | Pass |
| --- | ---: | ---: | ---: | ---: |
| Cold | 0 | 1 | 11 | 2 |
| Warm, clean, no-op build script edit, remove module, deleted install | 12 | 0 | 0 | 2 |
| Shared input edit | 4 | 0 | 8 | 2 |
| Generator input edit | 10 | 0 | 2 | 2 |
| Fetched package edit, changed option, add module | 11 | 0 | 1 | 2 |
| Passing test, first failing test, each cross-object | 0 | 0 | 1 | 0 |
| Repeated failing test, each restored cross-object | 1 | 0 | 0 | 0 |
| Syntax error | 0 | 0 | 0 | 1 |

Tests ran locally and the repeated failure still failed after a hit on the test executable. The syntax error matched plain Zig's exit, diagnostic and partial output. The build runner is outside the project action counts. Zig 0.17.1 also showed an independently cached `build.zig` and a miss after its no-op edit.

Two plain builds at the same path agreed. Every installed program and library matched plain Zig byte for byte, including the worker build in a different directory. Every program returned the expected value. The checker inspected Linux, macOS, Windows and WebAssembly objects and verified byte-identical restores without launching them.

The first comparison exposed a [worker path in static archives](../research/zig-and-scheduling.md#archive-paths). The [worker fix](../../internal/worker/server.go) keeps the library cache inside the staged tree. The fixture declares the library target explicitly and uses `$ORIGIN/../lib` for the consumer. This avoids differences from Zig's native target selection and build-directory search path. The checker compares the original bytes without rewriting paths.

## Live placement

All four enrolled Sortie workers participated at size 64 and 16 jobs. Each run made 142 remote requests across the complete sequence. No action retried locally. The first graph had 67 remote actions, one local C action and two pass-throughs. The shared edit sent exactly the 64 numbered programs back to workers.

| Zig | Compilations on workers 1 / 2 / 3 / 4 | Worker hits | Clean client hits |
| --- | --- | ---: | ---: |
| 0.16.0 | 55 / 39 / 23 / 25 | 0 | 68 |
| 0.17.1 | 44 / 37 / 24 / 30 | 7 | 68 |

The live runs used existing worker stores and fresh client stores. The checker lists the worker for each phase and artifact and marks worker hits separately.

## Resource samples

One run per row on a 32-thread Ryzen 9 7950X Linux x86-64 client with Go 1.27.5. The test used the [headless limits](../cookbook/headless.md#resource-limits) and a temporary filesystem in memory. Other checks overlapped. Treat timings as observations, never as acceptance thresholds. The compiler still runs for new work. A hit checks inputs and restores verified outputs.

Each cell below shows elapsed milliseconds for **cold / unchanged / clean rebuild**. The clean rebuild deletes both Zig output directories and retains Gust's cache. Cold starts with a fresh project and client cache. The Zig tool cache is shared. The worker column uses four simulated workers at sizes 8 and 256 and four live Sortie workers at 64.

| Zig | Size | Jobs | Plain Zig | Local Gust | Gust with workers |
| --- | ---: | ---: | ---: | ---: | ---: |
| 0.17.1 | 8 | 4 | 2359 / 38 / 2263 | 2281 / 19 / 130 | 6164 / 24 / 139 |
| 0.17.1 | 64 | 16 | 2504 / 66 / 2263 | 4255 / 57 / 302 | 10646 / 49 / 160 |
| 0.17.1 | 256 | 16 | 3490 / 235 / 3441 | 4739 / 166 / 207 | 5533 / 167 / 283 |
| 0.16.0 | 64 | 16 | 3316 / 76 / 2739 | 2848 / 78 / 917 | 14344 / 74 / 937 |
| 0.16.0 | 256 | 16 | 6105 / 317 / 5672 | 4395 / 238 / 1028 | 6465 / 224 / 1024 |

At size 256 on Zig 0.17.1 the clean rebuild was 16.6× faster with local Gust (3441 / 207). The first live build at size 64 took 4.25× as long as plain Zig (10646 / 2504). For this small per-program workload, forcing remote placement was expensive.

The following Zig 0.17.1 samples give client CPU milliseconds, largest process RSS in KiB and filesystem block reads plus writes in KiB. Each cell lists **plain / local / with workers**. Simulated workers contribute to the local process accounting. Live VM resources are excluded. Low block I/O reflects the memory filesystem and page cache.

| Size | Phase | CPU ms | Peak RSS KiB | Block I/O KiB |
| ---: | --- | ---: | ---: | ---: |
| 8 | Cold | 4423 / 4431 / 13954 | 207568 / 203516 / 285148 | 0 / 3508 / 0 |
| 8 | Warm | 90 / 47 / 51 | 41284 / 40964 / 41284 | 0 / 0 / 0 |
| 8 | Clean | 4378 / 337 / 341 | 208680 / 121500 / 118204 | 0 / 0 / 0 |
| 64 | Cold | 12717 / 15532 / 2119 | 210744 / 210392 / 209176 | 0 / 12268 / 1116 |
| 64 | Warm | 456 / 244 / 242 | 41284 / 41288 / 41284 | 0 / 648 / 0 |
| 64 | Clean | 13155 / 681 / 545 | 212496 / 119208 / 122232 | 0 / 80 / 0 |
| 256 | Cold | 41870 / 42000 / 55208 | 207556 / 210304 / 289020 | 0 / 0 / 48 |
| 256 | Warm | 1930 / 870 / 917 | 41284 / 41284 / 41028 | 0 / 0 / 4 |
| 256 | Clean | 40802 / 1171 / 1211 | 206808 / 117100 / 117568 | 0 / 0 / 0 |

## Reproduction

Follow the [verification guide](../cookbook/verification.md#generated-zig-projects) with seed 1 for the offline measurements and seed 42 for the live graph. The two Zig versions also passed simultaneous isolated runs with eight programs, seed 2 and one job each.
