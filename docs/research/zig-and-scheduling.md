---
kind: research
topic: Zig build internals, scheduling and file copies
audience: contributors
date: 2026-12-31
---

# Zig build internals, scheduling and file copies

Sources were read on 2026-12-31. **Tested** marks a local experiment.

## Zig

| Finding | Source | What follows for Gust |
| --- | --- | --- |
| Since 0.16, packages unpack into `zig-pkg/` beside `build.zig`. The global cache keeps only the archive | [0.16 release notes](https://ziglang.org/download/0.16.0/release-notes.html) | Packages are project files. Gust already caches them. Tested |
| Zig invites users to edit files in `zig-pkg`, and reuses an existing directory without checking its content | Release notes, Maker source in 0.17.1 | The directory name proves nothing. Hash every file, as Gust does |
| `-j` limits build steps. Each compiler still uses as many threads as there are CPUs | Maker and compiler source, 0.17.1 | Raising `-j` multiplies compiler threads on the client |
| Zig's own code generators use separate threads. With LLVM, analysis, code generation and linking share one | [Compiler source](https://codeberg.org/ziglang/zig/src/tag/0.17.1/src) | Local slots need a different weight for each backend |
| `--maxrss` defaults to total memory, and only steps that declare a limit count | Maker source | Zig does not protect the client from too many parallel compilers |
| Module paths become absolute in debug information | Compiler source | Compare builds at the same path |
| The build runner of 0.17 is built once per Zig installation, independent of `build.zig` | [0.17 release notes](https://ziglang.org/download/0.17.0/release-notes.html) | Its location can be remembered per installation |
| `zig build --listen=-` is now a protocol for editors | 0.17 release notes | Pass it through |
| Incremental compilation needs `--watch` | 0.17 release notes | Both stay with Zig |

## How other tools choose between local and remote

On 2026-12-31, the [Zig build-system guide](https://ziglang.org/learn/build-system/) describes a dependency graph whose independent steps can run concurrently. The [distcc manual](https://www.distcc.org/man/distcc_1.html#DESCRIPTION) describes the same separation between a local build driver and remotely scheduled compiler jobs and explains why the driver needs enough parallel steps to feed the worker pool. Gust currently adds one job per configured machine to Zig's automatic budget. Its worker pool can already use multiple streams per machine. An explicit per-worker slot count gives the launcher a capacity estimate before any connections are open. The default per-worker capacity is learned after connecting, so the first change keeps its existing estimate.

For the flagship Zig compiler, the [upstream source build](https://github.com/ziglang/zig/wiki/Building-Zig-From-Source) uses CMake and LLVM, Clang and LLD for a complete bootstrap with LLVM. A Zig-only compiler build exercises a different subset; use the LLVM bootstrap for flagship acceptance.

The [CMake build driver](https://cmake.org/cmake/help/latest/manual/cmake.1.html#build-a-project) uses the native tool's job count by default and supports the `CMAKE_BUILD_PARALLEL_LEVEL` environment default. Build presets and native options can supply their own choices. A CMake child environment default is sufficient to offer more work without editing the generated graph.

The [GNU Make maintainer's jobserver description](https://make.mad-scientist.net/papers/jobserver-implementation/) explains how a top-level `-j` grant is shared with recursive Make. Give Make that budget only at the top level when the caller has left its job count at the default. Keep inherited flags and jobservers in charge.

| Tool | Behavior | Lesson |
| --- | --- | --- |
| [Bazel](https://bazel.build/remote/dynamic) | Can run both and keep the first result. Local work starts after a delay. The documentation warns about overload | Do not run everything twice |
| [distcc](https://github.com/distcc/distcc/blob/master/man/distcc.1) | Prefers the client, unless it has less than a fifth of the total speed. Avoids a failed host for 60 seconds | Copy the pause after a failure |
| [icecream](https://github.com/icecc/icecream) | Prefers a free client with at least 70% of the fastest machine's speed | A margin of 10% is too small until estimates are proven |
| [FASTBuild](https://www.fastbuild.org/docs/options.html) | Starts the most expensive jobs first. Idle local cores also race remote jobs | Start large jobs first. Race only when nothing else is waiting |

## Copying files

| Finding | Source | What follows for Gust |
| --- | --- | --- |
| Cloning a file is atomic with respect to writers | [ioctl_ficlonerange](https://man7.org/linux/man-pages/man2/ioctl_ficlonerange.2.html) | Clone first, hash the clone, then rename it |
| Btrfs, XFS and several network file systems support it. ext4 does not | Linux source | Try it and fall back. Do not decide by name |
| Go uses `copy_file_range` only for a direct copy between two files | Go 1.27.5 source | Gust hashes while copying, so it never benefits today |
| On macOS, `clonefile` needs a new destination and copies attributes | Apple's manual page | Set permissions afterwards |

## Not verified

- Identical Zig output across machines and paths in general.
- Whether cleaning Zig's cache removes the build runner.
- icecream's 70% rule in its scheduler source. It appears in the README.
