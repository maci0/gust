---
kind: report
topic: repeated Cargo builds
audience: users, contributors
date: 2026-12-31
---

# Cargo builds in a row

**Building the same 32 crates again after deleting the target directory took 0.8 seconds. Plain Cargo needs [32 seconds](rust-routing.md) for them.** Gust now stores libraries that the client compiled, not only those from workers, and it keeps worker sessions open between Cargo builds.

| Build with `gust cargo build --release -j 32` | Time | From the cache | On workers | On the client | Longest connection |
| --- | ---: | ---: | ---: | ---: | ---: |
| First | 25.5 s | 0 | 19 | 14 | 7.0 s |
| Other sources, sessions still open | 23.4 s | 0 | 28 | 5 | 0.9 s |
| Same sources, target directory deleted | **0.8 s** | 32 | 0 | 1 | None |

The last build compiled only the program itself, because it links and the client did that the first time. Open sessions let the workers start earlier. They took 28 jobs instead of 19.

## Setup

The same as for the [routing measurements](rust-routing.md): 32 independent crates and one program, a client limited to 4 CPUs, and four Sortie machines with 4 CPUs each that already had the compiler. The three builds ran directly after each other with one client cache. Each ran once.

## Limits

One run of each kind shows the effect, not its exact size. Gust stores a library from the client only if it runs no procedural macro and is not compiled incrementally. The [design](../designs/rust-workers.md#results-from-the-client) explains why. Without a job count above the CPU count, Cargo uses sccache instead of this cache.
