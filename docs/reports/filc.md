---
kind: report
topic: Fil-C worker placement and replay
audience: users, contributors
date: 2027-01-01
---

# Four workers compiled all 16 Fil-C objects twice

The [live check](../../scripts/cppcheck/filc-live.sh) compared 16 native C objects and 16 dependency files against plain Fil-C 0.687 musl on Linux x86-64, then changed a shared header and repeated the comparison. All 64 comparisons passed. Between those builds, deleting the outputs produced 16 client hits without any worker traffic.

## Live placement

| Pass | Compiles per worker, in enrollment order | Tool setup sent, bytes | Actions sent, bytes | Actions received, bytes |
| --- | --- | ---: | ---: | ---: |
| Fresh client store | 4, 2, 9, 1 | 311,631,384 | 60,712 | 16,720 |
| Replay | 0, 0, 0, 0 | 0 | 0 | 0 |
| Header edit | 4, 4, 5, 3 | 3,424 | 15,954 | 7,566 |

One run per pass on an AMD Ryzen 9 7950X client, GNU Make 4.4.1 with four jobs, one slot per enrolled machine, forced remote placement, no kept sessions. Each command used `filcc -g -MD`, the package's `stdfil.h`, a project header and a fixed `SOURCE_DATE_EPOCH`. The script required 16 uncached worker results on each changed build and placement on all four machines. Worker stores were retained throughout.

Tool setup counts only the outgoing compiler stream. Action counts sum both directions separately. These counters exclude process bootstrap and transport framing outside Gust. Reusing the compiler reduced outgoing setup by 99.9989%, while the two-way action traffic fell 69.6% from 77,432 to 23,520 bytes. These figures cannot establish a 99% reduction in complete transport or total resources.

## zlib 1.4 on an offline worker

The [offline check](../../scripts/cppcheck/filc.sh) built the unmodified [zlib 1.4 release](https://zlib.net/) with `CC=filcc ./configure --static`, then ran `make -j2` after cleaning each time. The worker compiled all 19 objects on the cold pass. All four links stayed local. The next clean build used 19 client hits, with identical SHA-256 hashes for all 19 objects, the static archive and four linked programs. Every build produced the same externally defined symbol names and types and the same output from both upstream test suites.

| Build in run order | Wall s | User s | System s | Peak RSS KiB | Input blocks | Output blocks |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Plain Fil-C | 3.65 | 6.47 | 0.41 | 132,396 | 4,944 | 11,776 |
| Plain repeat | 3.70 | 6.58 | 0.44 | 131,532 | 0 | 11,592 |
| Gust, empty stores | 13.36 | 4.77 | 1.26 | 72,320 | 237,312 | 880,440 |
| Gust, client replay | 0.80 | 0.62 | 0.55 | 72,016 | 296 | 10,608 |

One sample per row on the same machine with Go 1.27.5, Zig 0.17.1 shim, Bubblewrap 0.13.1, a 3 GiB headless scope, three Go processors and one worker slot. GNU time measured each build command and the processes it accounted for. Peak RSS is a maximum, not a sum. Host file caches were retained and other builds shared the machine. Configuration, cleaning and tests were outside the timers.

Cold Gust took 3.66× as long as the first plain build. The worker received 79,877,801 bytes of outgoing tool setup plus 397,139 action bytes and returned 276,584 action bytes. Replay had no worker traffic. Against the first plain build, replay was 4.56× faster with 83.0% less CPU time and 45.6% lower peak RSS. These fall short of 10,000× and 99%. The comparison with the plain repeat includes a rise from zero to 296 input blocks.

### Independent compiler output

The second plain build matched 14 of the first 24 hashes. The independent worker build matched 12. Four plain compilations of `test/example.c` at `-O3` produced four distinct objects. `diffoscope` showed different machine instructions and section lengths. A separate `-O0 -g` worker comparison matched 24 of 24, but repeating the plain build changed `deflate.o` and dependent outputs. The checker reports these counts separately, requires byte equality on the small C and C++ fixtures, and requires every replayed artifact to match the original worker build.

## One program on two workers

On 2027-01-01, the [project guide](../guides/c-cpp.md#fil-c) built the two [compass sources](../../examples/c/src) as C with `filcc` and as C++17 with `fil++`. For each language two isolated local worker processes each compiled one source with Fil-C 0.687 musl on Linux x86-64. Neither worker returned a cache hit. Both links stayed on the client. All four plain and wrapped runs printed `north`.

Substituting `fil++` into the separate C++ example preserved the program output but sent neither object to a worker. The trace reported that `ctime` reads files omitted from Fil-C's dependency report. The [offline check](../../scripts/cppcheck/filc.sh) verifies the two supported commands, their placement and the program output.

## Reproduction

Follow the [compiler and live check instructions](../cookbook/traditional.md#verify-fil-c) with the pinned archives and explicitly allocated workers. A fresh action still runs the real compiler. A hit checks its inputs and restores verified outputs. This placement check alone makes no speed claim against the 10,000× target.
