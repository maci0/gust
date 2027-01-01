---
kind: report
topic: caching Zig programs with C code
audience: users, contributors
date: 2026-12-31
---

# Caching Zig programs that use C

**Clean rebuilds dropped from 827 to 49 ms on a 2-file C+Zig program and from 2.5 to 0.13 s on zstd; all four public C packages restored byte-for-byte.**

## Results

| Project | Zig | Build | Zig alone | With Gust |
| --- | --- | --- | ---: | ---: |
| 2 C files + libc | 0.17.1 | Clean | 827 ms | **49 ms** |
| 2 C files + libc | 0.17.1 | Unchanged | 18.3 ms | **15.4 ms** |
| [lz4](https://github.com/allyourcodebase/lz4) (1 compile) | 0.17.1 | Clean | 2,191 ms | **61 ms** |
| [zstd](https://github.com/allyourcodebase/zstd) (10 compiles) | 0.17.1 | Clean | 2,473 ms | **129 ms** |
| [libpng](https://github.com/allyourcodebase/libpng) (2 compiles) | 0.16.0 | Clean | 1,438 ms | **993 ms** |
| [libxml2](https://github.com/allyourcodebase/libxml2) (3 compiles) | 0.16.0 | Clean | 2,467 ms | **1,109 ms** |

All package compiles hit Gust's cache; remaining time on 0.16.0 is uncached `build.zig` compilation ([build.md](../architecture/build.md#the-build-script)). Cold first builds added 8–28% hashing overhead (zstd 2.7 vs 2.5 s; libpng 1.8 vs 1.4 s).

## What the public packages revealed

Three gaps found and fixed with tests:
- C-only Zig modules without a `.zig` file fell back to Zig.
- Module-level macros arrived outside C flags (also destabilizing downstream cache dirs until the static lib itself cached).
- Linked static libraries appeared in Zig's read list and failed header scanning.

## Header paths and file identity

On 2027-01-01, [four stale replays](../research/zig-c-inputs.md#header-paths-and-file-identity) reproduced on Linux x86-64 with Zig 0.16.0 and 0.17.1 at `0a1055b`. The [regression fixture](../../internal/app/cobject_test.go) at `98dd171` matched fresh plain ReleaseSmall objects before and after each edit on both versions. Every comparison used a new Zig project cache and retained Gust's store.

| Change | First result after edit | Repeat |
| --- | --- | --- |
| Replace a hard link or symlink with a separate identical copy | Local compile | Hit |
| Replace an identical copy with a hard link | Local compile | Hit |
| Create `sub` for `__has_include("sub/../optional.h")` | Local compile | Uncached |
| Create the search directory `inc/sub` for `__has_include("../optional.h")` | Local compile | Hit |

The [unit checks](../../internal/zig/foreign_test.go) also reject a link replaced during compilation and recover the original result after restoring an alias. [Parent checks](../../internal/zig/headers_test.go) reject traversal through a directory symlink that resolves to another file.

The first conservative implementation at `5fca960` left Capstone's `X86Disassembler.c` uncached. After retaining verifiable leading parents, the [pinned survey](../cookbook/verification.md#survey-public-zig-projects) verified 47 installed paths and nine clean hits in one sample with two jobs and no workers. Capstone and Gifsicle each restored two actions, Expat four and libffi one. No clean compile or pass-through occurred. Five executables had the [known RUNPATH variation](zig-survey.md#linux-shared-library-consumers) between plain builds. Gust's clean and cold outputs agreed.

The [verification checks](../cookbook/verification.md) passed with `GUST_TEST_ZIG=zig make check`, both Zig smoke runs, `make shimcheck` and all 61 changed statements covered. The compiler trace matched all 333 observed files on Zig 0.17.1 and 300 on 0.16.0 in ReleaseSmall. The [earlier 0.16 ReleaseFast procedure](../cookbook/verification.md) shared a 420 s limit with the 0.17.1 check and timed out after compiler selection. Only ReleaseSmall completed on 0.16.0. An initial translation test exceeded a 100 s package limit and passed in isolation and in the full suite. One Go worker binary comparison differed during concurrent commits. It passed again with the revision held fixed. The headless wrapper reported no systemd user session, so its cgroup limits were unavailable.

Run the [five object checks](../cookbook/verification.md), then reproduce the survey from the checkout root.

```sh
make zigsurvey ZIGSURVEY_FLAGS="--public --samples 1 --check-shared"
```

Repeat the completed Zig 0.16 C comparison using the binary from the survey build.

```sh
scripts/headless.sh go run ./scripts/ccodecheck --zig zig16 --optimize ReleaseSmall
```

The isolated ReleaseFast rerun at `570b29c` with Zig 0.16.0 and four Go threads completed within its separate 16-minute limit. All 304 compiler observations appeared in the notes. The outputs matched plain Zig byte for byte, including the edit, undo and diagnostic checks.

```sh
GOMAXPROCS=4 scripts/headless.sh go run ./scripts/ccodecheck --gust bin/gust --zig zig16 --optimize ReleaseFast
```

### Cost of checking aliases

The [existing benchmark](../../internal/zig/header_notes_bench_test.go) collects four facts with zero or 128 unrelated string constants. Medians of five alternating 300 ms samples per revision on a shared Ryzen 9 7950X, Go 1.27.5, one benchmark CPU. Time varied with other jobs. Both routes allocated 87 and 352 times per call respectively.

| Constants | Time µs, baseline → fixed | Heap bytes, baseline → fixed |
| ---: | ---: | ---: |
| 0 | 51.24 → 54.45 | 10,877 → 11,261 |
| 128 | 181.66 → 176.95 | 42,570 → 42,956 |

These samples show a small increase in memory use and no consistent speedup. They exclude compilation and restoration. Run [the header benchmark](zig-survey.md#header-note-cost) at `0a1055b` and `98dd171` to compare.

## Explicit-target objects on Sortie

On 2027-01-01 the [fleet fixture](../cookbook/fleet.md#verify-c-objects-in-zig-builds) compared plain Zig, Gust 0.10.0 and the new worker route. Both Zig versions produced byte-identical stripped AArch64 Linux musl objects, including one with mixed Zig and C. All four workers served one initial request each. There were no retries. With clean project directories the next build restored four client hits. Editing a project header invalidated only its consumer. A direct x86-64 object replayed from worker cache with zero source bytes. Custom includes stayed local and a missing header reproduced plain Zig's error.

The first three-worker trial compiled all three objects remotely on both versions. The following four-worker sample used fresh client stores and existing worker stores. Each first graph had one remote compilation and three worker hits. Unit 0 through 3 went to workers 3, 2, 4, 1 on Zig 0.17.1 and 1, 3, 2, 4 on Zig 0.16.0. Only unit 2 required compilation. Both edited requests hit worker 1. The other three objects stayed on the client.

| Zig | Phase | Plain ms | 0.10.0 / candidate ms | Client CPU ms | Largest RSS KiB | Wire bytes |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| 0.17.1 | First | 511 | 1022 / 6721 | 1782 / 1577 | 209940 / 207428 | 0 / 7575 |
| 0.17.1 | Clean | 482 | 71 / 71 | 120 / 122 | 27236 / 27096 | 0 / 0 |
| 0.17.1 | Header edit | 491 | 90 / 5156 | 143 / 137 | 67164 / 29304 | 0 / 868 |
| 0.16.0 | First | 953 | 2018 / 7755 | 2550 / 2299 | 220948 / 226860 | 0 / 7454 |
| 0.16.0 | Clean | 873 | 861 / 847 | 1610 / 1568 | 229108 / 227492 | 0 / 0 |
| 0.16.0 | Header edit | 849 | 868 / 5948 | 1605 / 1601 | 224136 / 225756 | 0 / 867 |

Each pair lists 0.10.0 then the candidate. One sample per row, 32-thread Ryzen 9 7950X Linux client, Go 1.27.5, four jobs and a 5 GiB headless memory limit. Other checks overlapped. Wire counts both directions on accepted actions, excluding session startup. Worker CPU and memory are excluded.

Forced remote placement paid connection setup on every miss. The first Zig 0.17.1 graph took 6.58× as long as 0.10.0 while reducing client CPU by 11.5%. The clean rebuild tied 0.10.0 and ran 6.79× faster than clean plain Zig. Neither the 10,000× speed target nor 99% resource reduction was reached. New compilations still run the real compiler. Hits still verify inputs and restore checked outputs.

## Header translation

On 2027-01-01, [Zig 0.17.1 translation caching](../designs/zig-c-code.md#translate-c-headers) cut an unchanged build from **19.4 ms to 9.9 ms**. A header edit took 35% longer. The [fixture](../cookbook/verification.md#zig-translation) installs one translated header with 2,048 extra function declarations. It compares bytes and checks that Gust hits for warm and clean builds and recompiles edits.

| Build | 0.10.0 wall ms | Candidate wall ms | Speed ratio | CPU ms before / after | Peak RSS KiB before / after |
| --- | ---: | ---: | ---: | ---: | ---: |
| Unchanged | 19.40 | 9.91 | 1.96× | 29.73 / 18.98 | 39,316 / 20,135 |
| Delete Zig outputs and cache | 67.97 | 51.18 | 1.33× | 77.24 / 61.13 | 40,815 / 20,558 |
| Edit an included header | 29.56 | 39.96 | 0.74× | 39.15 / 52.29 | 40,932 / 40,783 |

Published 0.10.0 versus the embedded-shim build on Linux x86-64, Ryzen 9 7950X, Go 1.27.5 and a 5 GiB headless limit. Values are medians of three groups of 12 runs after priming, on a shared host. CPU sums user and system time. Maximum resident size measures the largest process for each build. Warm CPU fell 36% and peak RSS fell 49%. Neither performance target was met. A new translation still runs the compiler in a fresh cache and checks header dependencies. A hit must still verify inputs and restore the generated file.

## Setup, limits & reproduce

32-thread Ryzen 9 7950X, no workers, debug mode; "Clean" deletes `.zig-cache` and `zig-out` (3–5 medians for small program; 1–2 sandboxed offline runs for packages). Small single-host samples; Zig debug builds match byte-for-byte only where plain Zig is deterministic ([exclusions](../designs/zig-c-code.md#what-stays-with-zig)). Verify via `make ccodecheck` ([verification.md](../cookbook/verification.md)).
