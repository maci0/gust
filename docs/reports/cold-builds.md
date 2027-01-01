---
kind: report
topic: cold builds with empty and populated Zig global caches
audience: users, contributors
date: 2027-01-01
---

# Cold Zig builds after 0.10.1

With empty compiler and Gust caches, the first native object took **163 ms instead of 2.28 s** on Zig 0.17.1. The eight-program build took **56.17 s instead of 54.62 s** in the same cache conditions. On an already populated Zig installation, the eight-program build took **1.41 s instead of 1.45 s**. The object improvement does not predict the cost of starting a build graph.

These comparisons include the [CPU query](native.md), [toolchain checks](toolchain.md#cold-fingerprints-after-0101), [output capture](capture.md) and [worker setup](worker-setup.md) together. The timed local routes never opened worker connections. See the worker report for live placements, cache state and traffic.

## First native object

Six rotated rounds per compiler, with a private home, fresh Zig global cache, new project and new Gust store for each participant. The replay removed the emitted object. All output bytes matched plain Zig. Both Gust versions had the same action key, one local compilation and a verified replay.

| Zig | Build | First ms | CPU ms | Peak KiB | Replay ms |
| --- | --- | ---: | ---: | ---: | ---: |
| 0.17.1 | Plain Zig | 69.4 | 552 | 175,676 | 28.41 |
| 0.17.1 | Gust 0.10.1 | 2,282 | 3,268 | 352,344 | 4.50 |
| 0.17.1 | Combined | 163.3 | 824 | 183,562 | 3.89 |
| 0.16.0 | Plain Zig | 86.0 | 538 | 172,680 | 29.56 |
| 0.16.0 | Gust 0.10.1 | 1,948 | 2,916 | 331,516 | 4.74 |
| 0.16.0 | Combined | 166.9 | 828 | 173,894 | 3.80 |

First-object time improved 14.0× and 11.7× over Gust 0.10.1. CPU fell 74.8% and 71.6%, and peak RSS fell 47.9% and 47.5%. Plain Zig still won both first builds. The [first-object benchmark](../cookbook/performance.md#first-object-with-empty-compiler-and-gust-caches) includes compiler startup and output publication.

## Eight debug programs

Zig 0.17.1, four jobs, three rotated rounds. Each route got a new project and Gust store. In the empty mode each route also got a new Zig global cache per round. In populated mode all three used the existing tool cache. Subsequent phases kept that global cache. The benchmark ran two samples per phase in each round after the first build.

| Initial global cache | Phase | Plain ms | 0.10.1 ms | Combined ms | CPU ms before → after | Peak MiB before → after |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Empty | Cold | 56,256 | 54,619 | 56,173 | 63,304 → 62,208 | 1,145 → 1,156 |
| Empty | Warm | 19.1 | 10.1 | 10.0 | 20.4 → 20.0 | 14.3 → 14.1 |
| Empty | Restore | 1,305 | 85.8 | 88.5 | 185 → 192 | 14.1 → 14.1 |
| Empty | Edit | 250 | 269 | 271 | 682 → 682 | 165 → 163 |
| Populated | Cold | 1,208 | 1,446 | 1,412 | 6,346 → 6,391 | 207 → 206 |
| Populated | Warm | 20.4 | 10.2 | 9.6 | 21.0 → 20.7 | 14.1 → 14.0 |
| Populated | Restore | 1,222 | 87.0 | 80.3 | 178 → 183 | 14.3 → 14.1 |
| Populated | Edit | 247 | 250 | 254 | 647 → 643 | 162 → 163 |

With an empty global cache the combined graph was 2.8% slower than 0.10.1 and used 1.7% less CPU. With the populated cache it was 2.3% faster but used 0.7% more CPU. Both edit medians increased. Cold ranges overlapped in both modes. The samples are too small to establish consistent graph improvements.

Across 126 timed builds the [checker](../../scripts/routebench/main.go) ran the first executable and verified the generated value. Gust traced eight local compiles on each first build, eight hits on warm and restore, then seven hits and one compile on each edit. There were no retries or unexpected passes. Restore deletes both the project cache and installed outputs. A separate [generated graph](../cookbook/verification.md#generated-zig-projects) checks every supported artifact, test execution and diagnostics.

## Reproduction and limits

Run [the empty global cache comparison](../cookbook/performance.md#include-zigs-own-first-use) and repeat without `--fresh-global` for the populated comparison. These are medians from a shared Linux x86-64 Ryzen 9 7950X host, Go 1.27.5, `GOMAXPROCS=4`, embedded Zig shim, tmpfs and the default headless limits. CPU sums client user and system time across descendants. RSS is the largest single process. Both Gust builds reported zero block writes and zero wire bytes in these local trials. The compiler still writes to tmpfs.

Whole builds remain short of 10,000× speed and 99% resource savings. A new compilation runs the real compiler. A cache hit verifies inputs and restores checked outputs. The follow-up below isolates the build runner, which a direct object does not require.

## First Maker compilation

**A fresh eight-program graph took 9.42 s instead of 67.25 s** against Gust `891f1cb` on a Ryzen 9 7950X. On a second Linux machine the same comparison with plain Zig gave **9.75 s instead of 67.28 s**. This improvement applies to starting with an empty Zig global object cache. With the usual populated compiler cache, a fresh project and store took 2.6% longer than before.

The [isolated benchmark](../cookbook/performance.md#measure-maker-without-a-project) on the second host took 62.78 s for Zig's stock Maker probe and 5.37 s for [Gust's bootstrap](../designs/hot-path.md#first-maker-compilation), one run each without a project. The same installed Maker source produced a 38,933,124 byte executable instead of 4,458,216 bytes. The first host's [stock probe](../research/zig-and-scheduling.md#first-graph-on-an-empty-zig-installation-cache) took 57.46 s. Two bootstrap benchmark runs there took 5.55 and 5.85 s.

### Whole builds

Medians from two rotated rounds of Zig 0.17.1, eight debug programs and `-j3`. Each first build used a new project and Gust store. Only the populated rows inherited Zig's global cache. CPU includes client descendants, RSS is the largest single process, and writes count kernel-reported block I/O. The ranges show both observed wall times.

| CPU | Global cache | Route | Wall s | Range s | CPU s | RSS MiB | Written MiB |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: |
| 7950X | Empty | Previous Gust | 67.25 | 66.10–68.39 | 73.46 | 1,171.6 | 444.2 |
| 7950X | Empty | Candidate | 9.42 | 9.25–9.59 | 17.30 | 321.0 | 479.6 |
| 5950X | Empty | Plain Zig | 67.28 | 66.57–67.98 | 75.12 | 1,157.4 | 318.8 |
| 5950X | Empty | Candidate | 9.75 | 9.74–9.76 | 19.16 | 322.8 | 478.8 |
| 7950X | Populated | Plain Zig | 2.54 | 2.02–3.07 | 8.41 | 208.6 | 258.2 |
| 7950X | Populated | Previous Gust | 3.23 | 2.66–3.80 | 9.75 | 200.7 | 382.7 |
| 7950X | Populated | Candidate | 3.32 | 2.81–3.82 | 9.61 | 198.6 | 382.6 |

With empty caches, the 7950X saw 7.14× faster wall time, 76.5% less CPU and 72.6% lower peak RSS. Writes increased 8.0%. The 5950X saw 6.90× faster wall time, 74.5% less CPU and 72.1% lower peak RSS against plain Zig. Writes increased 50.2%. These results fall short of 10,000× speed and 99% resource savings. Regular Zig can still incur its own first setup cost after Gust has built Maker.

Retaining the global cache, each round then measured one unchanged build, one restore after deleting the project cache and outputs, and one source edit. All entries are wall milliseconds.

| CPU | Initial cache | Route | Warm | Restore | Edit |
| --- | --- | --- | ---: | ---: | ---: |
| 7950X | Empty | Previous Gust | 20.1 | 165.5 | 563.6 |
| 7950X | Empty | Candidate | 16.6 | 140.0 | 465.1 |
| 5950X | Empty | Plain Zig | 25.8 | 2,127.4 | 407.7 |
| 5950X | Empty | Candidate | 16.5 | 177.4 | 420.3 |
| 7950X | Populated | Plain Zig | 33.2 | 2,920.7 | 628.1 |
| 7950X | Populated | Previous Gust | 14.6 | 245.6 | 652.0 |
| 7950X | Populated | Candidate | 13.5 | 117.7 | 457.0 |

The 5950X edit took 3.1% longer with Gust. On the 7950X with initially empty caches, warm CPU rose from 27.5 to 32.3 ms and restore CPU from 163.0 to 180.5 ms. Two rounds on shared hosts cannot establish small differences reliably.

The [checker](../../scripts/routebench/main.go) verified the first program's generated value. Every Gust cold build had eight local compiles, warm and restore had eight hits, and edits had seven hits and one compile. No passes, retries, workers or wire traffic. [Separate tests](../../internal/zig/maker_test.go) compare cold and repeated AArch64 artifacts against the direct compiler on 0.16.0 and 0.17.1.

### Reproduce the comparison

Both hosts used Btrfs on Linux x86-64. The 7950X used Go 1.27.5, an embedded shim, `GOMAXPROCS=3` and headless limits of 3 GiB and 900 tasks. The 5950X used 9 GiB and 1,800 tasks, with three Go processors for the isolated benchmark. Candidate `2d80295` precedes [runner record validation](../../internal/zig/startup.go) for older readers. Build the baseline in an isolated directory, then run from the current checkout with an ordinary populated Zig cache.

```sh
mkdir -p .scratch
stage=$(mktemp -d "$PWD/.scratch/maker.XXXXXXXX")
git archive 891f1cb | tar -x -C "$stage"
(cd "$stage" && REVISION=891f1cb scripts/headless.sh scripts/build.sh gust)
make build
export GOMAXPROCS=3 TMPDIR="$stage"
scripts/headless.sh go run ./scripts/routebench --baseline "$stage/gust" --parts 8 --routes none-3@old,none-3 --rounds 2 --repeat 1 --fresh-global
scripts/headless.sh go run ./scripts/routebench --baseline "$stage/gust" --parts 8 --routes plain-3,none-3@old,none-3 --rounds 2 --repeat 1
```

To compare plain Zig and the candidate with independent empty global caches on a second host, run this after building Gust.

```sh
scripts/headless.sh go run ./scripts/routebench --parts 8 --routes plain-3,none-3 --rounds 2 --repeat 1 --fresh-global
```
