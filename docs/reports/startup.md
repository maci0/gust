---
kind: report
topic: remembering Zig's startup answers
audience: contributors
date: 2026-12-31
---

# Startup without asking Zig again

**A warm build graph takes 42% less time than in version 0.6.0, and a warm object 53% less.** Gust no longer starts Zig three times to learn what it already knows, and it checks the toolchain on several threads.

| Warm build | 0.6.0 median | New median | 0.6.0 P95 | New P95 |
| --- | ---: | ---: | ---: | ---: |
| Build graph with four executables | 15.51 ms | **8.93 ms** | 17.20 ms | 9.63 ms |
| One object | 8.41 ms | **3.94 ms** | 9.16 ms | 4.34 ms |

The new version was faster in all 80 pairs of both workloads. The median saving within a pair was 6.6 ms for the graph and 4.4 ms for the object. In a separate run before the toolchain check used several threads, the savings were 5.0 and 3.0 ms.

## Method

The [paired comparison](../../scripts/compare-builds.py) alternated release 0.6.0 and the new version with Zig 0.17.1 on an AMD Ryzen 9 7950X. Every action had to hit the client cache with the same key and the same output. Both versions were built from source with the same Go and Zig. The projects and caches were in `/tmp`, which is in memory on this computer. [Builds on a disk](outputs.md) differ more.

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py path/to/before path/to/after --samples 80
```

Before the change, the three questions cost this much on their own. They partly overlapped.

| Question | Time |
| --- | ---: |
| `zig env` and the CPU query | 5.2 ms |
| Where the build runner is | 4.9 ms |
| Whether the toolchain changed | 2.6 ms |

The last one still runs in every build. It now reads the metadata of the 1,153 relevant library files on up to eight threads, which takes 1.3 ms. Files are still hashed in the same order, so [cache keys stay the same](../../internal/zig/fingerprint_test.go).

## Limits

This applies to Linux and to a native compiler named `zig` with its library beside it. The first build after a change asks Zig again. The [design](../designs/hot-path.md#2-remember-compiler-discovery) lists what counts as a change, and the [tests](../../internal/zig/startup_test.go) cover them.
