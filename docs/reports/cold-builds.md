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

Whole builds remain short of 10,000× speed and 99% resource savings. A new compilation runs the real compiler. A cache hit verifies inputs and restores checked outputs. The next measurement to isolate is Zig's initial build runner setup, which a direct object does not require.
