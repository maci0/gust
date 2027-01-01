---
kind: report
topic: cold compiler output capture
audience: contributors
date: 2027-01-01
---

# Cold output capture

For eight Zig programs on Btrfs, median fresh build time fell from **2,022 to 1,950 ms** (1.04×), with **4.9% less CPU** than 0.10.1. Warm builds improved, clean restores and single edits were slower, and writes were nearly unchanged. Plain Zig took 1,716 ms on the fresh build. This shared-host trial does not establish a consistent speedup or meet the 10,000× speed and 99% resource goals. A fresh compile runs Zig. Cache hits still check inputs and restore verified outputs.

## Revised build

Gust 0.10.1 hashed each source output twice. [Revision `324ae5c`](../../internal/store/capture.go) opens it once, stages it privately and compares every byte with the source while computing one SHA-256 digest. It rechecks the path and metadata before atomic publication. The [first trial](#first-revision) exposed slower clean restores on Btrfs. The revised design skips reflinks when allocated blocks fall short of the logical size.

[Routebench](../../scripts/routebench/main.go) rotated plain Zig 0.17.1, Gust 0.10.1 and the candidate on the same eight-program graph with four jobs. Each route used distinct source markers. Three fresh builds per route started with empty project and Gust caches and a populated Zig global cache. Nine runs per repeated phase followed. Warm builds kept the project cache. Clean restores deleted the project cache and installed outputs while retaining Gust's store. Edits changed one program at a time.

Each timed run checked the first program's output. Gust traces showed eight local misses when fresh, eight hits when warm or clean, and seven hits plus one local compile after an edit. No retries, delegated actions, workers or network transfers.

Each cell shows plain Zig / 0.10.1 / candidate. Values are medians except for the slowest run (nearest-rank p95). Peak RSS covers the largest single process. Writes come from the Linux block output counter.

| Phase | Wall ms | Slowest ms | CPU ms | Peak MiB | Written MiB |
| --- | ---: | ---: | ---: | ---: | ---: |
| Fresh store | 1,716 / 2,022 / 1,950 | 1,722 / 2,102 / 2,055 | 7,238 / 8,005 / 7,614 | 203 / 210 / 209 | 258 / 382 / 382 |
| Warm | 19.0 / 10.6 / 9.7 | 22.2 / 10.8 / 11.0 | 47.0 / 22.0 / 20.3 | 39.6 / 14.6 / 14.1 | 0 / 0 / 0 |
| Clean restore | 1,743 / 71.8 / 75.2 | 1,889 / 108 / 112 | 7,439 / 128 / 129 | 210 / 14.5 / 14.3 | 258 / 0.21 / 0.23 |
| Single edit | 350 / 361 / 366 | 372 / 399 / 392 | 728 / 740 / 762 | 161 / 165 / 164 | 24.1 / 36.2 / 36.1 |

The [paired checker](../cookbook/verification.md#compare-two-gust-revisions) alternated the two Gust binaries on identical warm inputs and verified every output digest and action key. The 0.16.0 graph's paired median saving was negative (−0.27 ms) despite the small decrease in its overall median.

| Zig | Workload | Median ms before → after | p95 ms before → after | Candidate faster |
| --- | --- | ---: | ---: | ---: |
| 0.17.1 | Four programs | 9.49 → 9.28 | 10.38 → 10.26 | 22/40 |
| 0.17.1 | One object | 4.56 → 4.43 | 4.95 → 4.80 | 24/40 |
| 0.16.0 | Four programs | 25.50 → 25.48 | 27.18 → 27.82 | 19/40 |
| 0.16.0 | One object | 4.70 → 4.63 | 5.25 → 5.37 | 21/40 |

### Capture alone

The [benchmark](../../internal/store/capture_bench_test.go) uses a 10,465,122-byte Zig executable and three deterministic synthetic payloads. Each iteration rewrites the source sequentially, times capture through publication, checks the manifest and every blob byte, then removes that blob. The store directories persist. Only capture contributes to the timer and allocation counts.

Capturing the rewritten executable improved **1.51× on Btrfs** and **1.19× on tmpfs**. Each cell shows 0.10.1 → candidate over five alternating runs of 40 captures per version and size. Times summarize per-operation averages. The slowest average is also the nearest-rank p95.

| Filesystem | Output | Median µs | Slowest µs | Heap bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Btrfs | 4 KiB | 64.0 → 55.9 | 67.2 → 58.3 | 5,057 → 4,324 | 46 → 35 |
| Btrfs | 80 KiB | 137.5 → 108.3 | 142.1 → 110.0 | 4,270 → 3,505 | 46 → 35 |
| Btrfs | 12.6 MB | 12,367 → 8,607 | 12,425 → 9,584 | 4,494 → 3,719 | 46 → 33 |
| Btrfs | Zig executable | 10,631 → 7,036 | 10,978 → 7,364 | 4,493 → 3,719 | 46 → 33 |
| tmpfs | 4 KiB | 38.0 → 29.5 | 41.4 → 31.8 | 4,280 → 3,581 | 46 → 35 |
| tmpfs | 80 KiB | 116.3 → 88.1 | 122.1 → 89.3 | 3,467 → 2,818 | 46 → 35 |
| tmpfs | 12.6 MB | 14,753 → 12,201 | 14,815 → 12,901 | 3,675 → 3,025 | 46 → 35 |
| tmpfs | Zig executable | 12,198 → 10,261 | 12,411 → 10,780 | 3,674 → 3,024 | 46 → 35 |

Reflinking a fresh 80 KiB output cost more than buffered copying in an exploratory Btrfs run. The [design](../designs/hot-path.md#7-capture-compiler-outputs-with-one-digest) tries reflinks from 1 MiB up for fully allocated outputs. The buffered path reads the source twice and also reads the staged copy. That extra read keeps the byte comparison independent of timestamps. It saves hashing work but increases logical read volume. Separate mounts for blob shards require another verified copy.

### Restoring the original sparse layout

Three batches of 50 verified installs each on Btrfs used the compiler's [original sparse executable](../research/zig-and-scheduling.md#reusing-sparse-outputs) as input. Median time per install was **6.67 ms** after the original sequential import, **10.18 ms** after a reflink and **6.80 ms** after revised capture. Copying sparse files sequentially gives up the write savings of the first trial to keep subsequent restores close to the baseline. Block allocation only guides the copy choice. All paths check contents.

## First revision

Revision `b2d8046` tried to clone every output of 1 MiB or larger. Capturing a newly written **10,465,122-byte Zig executable** took **11.17 → 7.72 ms** on Btrfs (1.45×) and **12.96 → 10.58 ms** on tmpfs (1.22×).

### Initial capture results

Same setup as the [revised capture benchmark](#capture-alone), comparing 0.10.1 → `b2d8046`.

| Filesystem | Output | Median µs | Slowest µs | Heap bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Btrfs | 4 KiB | 69.8 → 57.5 | 84.4 → 68.3 | 5,059 → 4,324 | 46 → 35 |
| Btrfs | 80 KiB | 139.7 → 117.7 | 170.7 → 127.0 | 4,270 → 3,537 | 46 → 35 |
| Btrfs | 12.6 MB | 13,166 → 9,524 | 13,681 → 9,822 | 4,492 → 3,719 | 46 → 33 |
| Btrfs | Zig executable | 11,172 → 7,722 | 11,892 → 10,211 | 4,493 → 3,719 | 46 → 33 |
| tmpfs | 4 KiB | 44.6 → 28.7 | 47.0 → 29.9 | 4,282 → 3,618 | 46 → 35 |
| tmpfs | 80 KiB | 122.9 → 90.8 | 127.5 → 92.3 | 3,467 → 2,799 | 46 → 35 |
| tmpfs | 12.6 MB | 15,422 → 13,177 | 16,105 → 14,099 | 3,674 → 3,024 | 46 → 35 |
| tmpfs | Zig executable | 12,959 → 10,582 | 13,056 → 11,091 | 3,674 → 3,024 | 46 → 35 |

### Complete Zig builds

With the same setup as the [revised build](#revised-build), this first trial on Btrfs wrote **32% less** on a cold build and ran **0.9% faster** than 0.10.1. Cold CPU rose 6.4%. Clean restores took 22% longer and edits took 11% longer.

| Phase | Wall ms | Slowest ms | CPU ms | Peak MiB | Written MiB |
| --- | ---: | ---: | ---: | ---: | ---: |
| Fresh store | 1,917 / 2,143 / 2,123 | 2,193 / 2,353 / 2,337 | 7,708 / 8,243 / 8,772 | 208 / 206 / 207 | 258 / 382 / 259 |
| Warm | 24.2 / 11.4 / 10.9 | 35.0 / 19.7 / 14.9 | 55.9 / 22.5 / 23.5 | 39.3 / 14.6 / 14.4 | 0 / 0 / 0 |
| Clean restore | 1,766 / 77.0 / 93.5 | 2,058 / 112 / 121 | 7,437 / 129 / 176 | 207 / 14.5 / 14.4 | 258 / 0.21 / 0.29 |
| Single edit | 358 / 386 / 426 | 420 / 470 / 534 | 737 / 791 / 878 | 163 / 161 / 164 | 24.1 / 36.2 / 24.2 |

The [paired checker](../cookbook/verification.md#compare-two-gust-revisions) also alternated both binaries on identical warm inputs, checking every output digest and action key. Across 40 pairs per workload the Zig 0.17.1 graph median moved from 10.35 to 10.32 ms and one object from 4.58 to 4.70 ms. Zig 0.16.0 moved from 25.17 to 25.57 ms and 4.83 to 4.63 ms respectively.

## Reproduce

Shared Ryzen 9 7950X, Linux x86-64, Go 1.27.5, Zig 0.17.1, four Go processors, 5 GiB headless limit. The checkout used Btrfs and `/tmp` used tmpfs. The overlay applies 0.10.1's capture entry point to the same benchmark. Build both test executables and the Zig fixture.

```sh
export GOMAXPROCS=4 GUST_HEADLESS_MEMORY=5G
mkdir -p .scratch/bench
git show v0.10.1:internal/store/store.go > .scratch/capture-store.go
printf '%s\n' '{"Replace":{"internal/store/store.go":".scratch/capture-store.go"}}' > .scratch/capture-overlay.json
scripts/headless.sh go test -overlay=.scratch/capture-overlay.json -c -o .scratch/store-old.test ./internal/store
scripts/headless.sh go test -c -o .scratch/store-new.test ./internal/store
scripts/headless.sh zig build-exe examples/zig/src/north.zig -femit-bin=.scratch/zig-exe
```

Alternate the first binary of each pair.

```sh
for fs in "$PWD/.scratch/bench" /tmp; do
    for version in old new new old old new new old old new; do
        scripts/headless.sh env TMPDIR="$fs" ".scratch/store-$version.test" -test.run '^$' -test.bench '^BenchmarkCapture$' -test.benchtime=40x -test.benchmem -capture-input .scratch/zig-exe || exit 1
    done
done
```

On the revised candidate, compare repeated installs after a sequential import, a clone where supported and normal capture.

```sh
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" .scratch/store-new.test -test.run '^$' -test.bench '^BenchmarkInstallCaptured$' -test.benchtime=50x -test.count 3 -capture-input .scratch/zig-exe
```

Build the candidate and use the verified release as the baseline.

```sh
scripts/headless.sh env BINDIR="$PWD/.scratch/v0101" scripts/release-install.sh v0.10.1
make build
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go run ./scripts/routebench --routes plain-4,none-4@old,none-4 --parts 8 --rounds 3 --repeat 3 --baseline .scratch/v0101/gust --out .scratch/routes.jsonl
```

Compare warm builds with matched inputs.

```sh
for compiler in zig zig16; do
    scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py .scratch/v0101/gust bin/gust --zig "$compiler" --samples 40 || exit 1
done
```
