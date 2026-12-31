---
kind: report
topic: caching Zig programs with C code
audience: users, contributors
date: 2026-12-31
---

# Caching Zig programs that use C

**A new checkout of a small Zig program with two C files builds in 50 ms instead of 820 ms, and the public zstd package in 0.13 instead of 2.5 seconds.** Four public packages of C libraries were restored completely and byte for byte.

## Results

| Project | Zig | Build | Zig alone | With Gust |
| --- | --- | --- | ---: | ---: |
| Program with two C files and the C library | 0.17.1 | New checkout | 827 ms | **49 ms** |
| The same | 0.17.1 | Nothing changed | 18.3 ms | **15.4 ms** |
| [lz4](https://github.com/allyourcodebase/lz4), 1 compilation | 0.17.1 | New checkout | 2,191 ms | **61 ms** |
| [zstd](https://github.com/allyourcodebase/zstd), 10 compilations | 0.17.1 | New checkout | 2,473 ms | **129 ms** |
| [libpng](https://github.com/allyourcodebase/libpng), 2 compilations | 0.16.0 | New checkout | 1,438 ms | **993 ms** |
| [libxml2](https://github.com/allyourcodebase/libxml2), 3 compilations | 0.16.0 | New checkout | 2,467 ms | **1,109 ms** |

Every compilation of the four packages came from the cache. For the last two, the rest of the time is Zig 0.16 compiling `build.zig`, which [Gust cannot cache](../architecture/build.md#the-build-script) in that version. All installed files were identical to those of Zig alone.

The first build with Gust takes 8 to 28% longer than Zig alone, because Gust hashes everything the result depends on. zstd took 2.7 instead of 2.5 seconds and libpng 1.8 instead of 1.4.

## What the public packages revealed

Three problems did not show up in the generated project:

- Packages of C libraries use Zig modules without a Zig file. Gust returned them to Zig.
- Macros for a whole module arrive outside the list of C options. Gust returned those too.
- Zig lists a linked static library among the files it read. Gust searched it for header names and could not store what it found.

All are fixed and have a test. The second one also affected programs that link such a library. Zig gives the library another cache directory in each clean build, so their arguments changed. With the library in Gust's cache, its directory stays the same.

## Setup

An AMD Ryzen 9 7950X with 32 hardware threads, no workers and optimization turned off. "New checkout" means that `.zig-cache` and `zig-out` were deleted before the build. The small program was built three to five times per tool, and the table shows medians. The packages were built once or twice in a sandbox without network access or a home directory.

## Limits

These are small samples from one computer. Zig's Debug builds are not reproducible for every program, so equal bytes can be expected only where two plain builds agree. The [design](../designs/zig-c-code.md#what-stays-with-zig) lists what is not cached.

## Reproduce

The [checker](../cookbook/verification.md) builds a similar program and compares it with Zig alone.

```sh
make ccodecheck
```
