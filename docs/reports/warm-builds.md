---
kind: report
topic: cached builds compared with Zig alone
audience: users, contributors
date: 2026-12-31
---

# Cached builds, with and without Gust

**When nothing changed, Gust 0.7.0 is faster than Zig's own cache in all three workloads.** Four small programs used to be slower with Gust. The [earlier measurements](shim.md) gave 23.6 ms for them, against 13.8 ms for Zig alone.

| Cached build | Zig alone | With Gust | Runs each |
| --- | ---: | ---: | ---: |
| 4 small executables | 13.4 ms | **8.5 ms** | 24 |
| 64 objects | 96.4 ms | **26.9 ms** | 24 |
| 4 executables and a build script in a fresh checkout | 748 ms | **59 ms** | 8 |

All values are medians. The 95th percentiles of the first two rows were 15.3 and 9.2 ms, and 102.4 and 28.7 ms.

In the first two rows, both tools had a complete cache. In the last row, `.zig-cache` and `zig-out` were deleted before each run. Zig keeps its results in the project, so it had to compile again. Gust keeps them outside the project.

For the same reason, a copy of the example in a second folder took 61 ms with Gust and 765 ms with Zig alone, in one run each.

## Setup

An AMD Ryzen 9 7950X with 32 hardware threads, Zig 0.17.1, no workers and projects in `/tmp`, which is in memory on this computer. The first two rows allowed four parallel jobs and rotated the order of the tools in each round. The last row alternated both tools on the [example project](../../examples/zig). The first run with Gust took 563 ms, because `build.zig` itself was not in the cache yet.

## Limits

These builds compile nothing. The first build after a change costs about the same as with Zig alone. Projects with C code, system libraries or [other inputs Gust cannot check](../contracts/cli.md#eligibility) use Zig's own cache for those parts.

## Reproduce

This prints the first two rows. The rows named Zig use the released shim.

```sh
make shimbench
```
