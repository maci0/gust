---
kind: design
topic: reducing time, CPU, memory and I/O per build
audience: contributors
status: in progress
---

# Make the hot path do less

The owner's targets are 10,000× faster and 99% fewer resources. The way to approach them is to **remove work**, then speed up what is left. This page lists the known costs in order. The [plan](../roadmaps/plan.md#3-performance-and-resource-use) tracks progress.

## Where a warm build spends its time

| Step | Runs | Known cost | Direction |
| --- | --- | --- | --- |
| `zig env` | Once per build | Part of the 5.1 ms discovery time on Zig 0.17.1 | Remember the answer while the compiler, its library, the relevant environment and the working directory are unchanged |
| Native CPU query | Once per build | Runs alongside `zig env` | Remember it for the current boot and the exact compiler. Include the kernel's CPU feature list in the key |
| Toolchain fingerprint | Once per build | 2.9 ms to check every library file's metadata | Check in parallel. A directory timestamp alone would miss an edited file, so it cannot replace this |
| Locating the build runner | Once per build | About 5.7 ms on Zig 0.17.1 | Remember the runner path for the same compiler, build file and options |
| Compiler shim | Once per action | 0.28 ms | Already small |
| Reading and hashing sources | Once per action | Repeats for files shared between actions | Hash each file once per build, then confirm its metadata for later actions |
| Reading the action record | Once per action | One file and one JSON document | Measure before changing the format |
| Restoring outputs | Once per action | Reads, hashes and writes every output | Skip when the exact output is already in place. Otherwise try a copy-on-write clone |

## Rules

1. **Never trade away a check.** Remembered values need a key that covers every input. An [invalidation test](../../AGENTS.md#compiler-and-worker-boundaries) comes with each one.
2. **A file changed during the build must still be noticed.** Compare size, modification time, change time and inode. If a file changed too recently for its timestamp to be reliable, hash it again.
3. **Never expose the cache to writes.** No hard links into it.
4. **Measure all four resources.** Report time, CPU, peak memory and I/O for each change.

## SIMD

Go's standard library already uses hardware SHA-256 and optimized byte search. Custom vector code is worth adding only for the source scanner, and only if profiling shows it matters after repeated hashing is gone. Go's portable SIMD package is still experimental, so a release cannot depend on it. Any vector version needs the scalar scanner as its reference in randomized tests.

## Transfers

A debug object can be ten times larger than the source that produced it, so the download dominates remote builds. In order:

1. Avoid the transfer by [compiling where it finishes first](scheduling.md).
2. Send several small files without waiting for a reply to each.
3. Compare compression levels on real outputs over real links, using the [transfer benchmarks](../reports/codecs.md).
4. Skip outputs the client already has. The worker can announce hashes before sending.

## Limits

A build that needs a new compilation takes at least as long as that compiler process. Gust can only run such processes in parallel or avoid them. The large ratios are possible where a cache hit replaces a long compilation, and reports must name that comparison.
