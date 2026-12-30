---
kind: report
topic: remembering Zig's startup answers
audience: contributors
date: 2026-12-31
---

# Startup without asking Zig again

**A warm build takes about a third less time than in version 0.6.0.** Gust no longer starts Zig three times to learn what it already knows.

| Warm build | 0.6.0 median | New median | 0.6.0 P95 | New P95 |
| --- | ---: | ---: | ---: | ---: |
| Build graph with four executables | 15.60 ms | **10.47 ms** | 17.09 ms | 11.17 ms |
| One object | 7.97 ms | **5.00 ms** | 8.85 ms | 5.48 ms |

The new version was faster in all 80 pairs of both workloads. The median saving within a pair was 5.0 ms for the graph and 3.0 ms for the object.

## Method

The [paired comparison](../../scripts/compare-builds.py) alternated release 0.6.0 and the new version with Zig 0.17.1 on an AMD Ryzen 9 7950X. Every action had to hit the client cache with the same key and the same output. Both versions were built from source with the same Go and Zig.

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py path/to/before path/to/after --samples 80
```

Before the change, the three questions cost this much on their own. They partly overlapped.

| Question | Time |
| --- | ---: |
| `zig env` and the CPU query | 5.2 ms |
| Where the build runner is | 4.9 ms |
| Whether the toolchain changed | 2.6 ms |

The last one still runs in every build. It is now the largest cost at startup that Gust controls.

## Limits

This applies to Linux and to a native compiler named `zig` with its library beside it. The first build after a change asks Zig again. The [design](../designs/hot-path.md#2-remember-compiler-discovery) lists what counts as a change, and the [tests](../../internal/zig/startup_test.go) cover them.
