---
kind: research
topic: Zig build internals, scheduling and file copies
audience: contributors
date: 2026-12-31
---

# Zig build internals, scheduling and file copies

Read 2026-12-31. **Tested** = local experiment.

## Zig

### Cold toolchain identity

Checked 2027-01-01 against installed Go 1.27.5, Zig 0.17.1 and the [0.10.1 fingerprint](https://github.com/ywy50/gust/blob/v0.10.1/internal/zig/fingerprint.go). The compiler accounts for 185,530,576 of the [225,942,955 pure Zig bytes](../reports/toolchain.md). The full library has 19,516 files totaling 187,863,160 bytes. A cold mixed build streams the compiler twice, once before each library. Both streams begin with the same framed executable bytes. The two metadata keys use different version strings.

[Go's hash.Cloner](https://pkg.go.dev/hash#Cloner) copies an independent state. It can be unavailable or return an error. State can contain input bytes, so keep it in memory. [os.ReadDir](https://pkg.go.dev/os#ReadDir) sorts each directory by name. Visiting children in those slots gives [WalkDir order](https://pkg.go.dev/io/fs#WalkDir) without a global sort. [DirEntry.Info](https://pkg.go.dev/io/fs#DirEntry) can describe a symlink or an earlier observation, so check regular files and compare a fresh walk before publishing.

The [Go memory model](https://go.dev/ref/mem#Channel_communication) orders an unbuffered receive before the matching send completes. With two alternating buffers, sending the second waits until the consumer finishes hashing the first. In a local probe on 2027-01-01, three runs of eight fresh pure fingerprints each gave median times of 124 ms sequential and 98 ms with two 256 KiB buffers. Doubling them again saved less than 1 ms. CPU cost varied. These are component timings on a shared Ryzen 9 7950X, with the Zig files already in the OS page cache.

Moving the second walk after hashing leaves more time for a file to change between inspection and open. On Linux, [open(2)](https://man7.org/linux/man-pages/man2/open.2.html) documents that `O_NOFOLLOW` rejects a symlink at the final path component, and `O_NONBLOCK` avoids waiting for a FIFO writer while regular files still use ordinary I/O. [Go's Unix file implementation](https://go.dev/src/os/file_unix.go) also avoids toggling nonblocking mode when it was requested at open. Checked 2027-01-01 on Go 1.27.5. An additional descriptor stat cost about 4.5 MB of heap per fresh mixed lookup in two four-iteration trials. The flags plus stat reduced mean wall time from 355 to 327 ms in that probe.

### Timing a delegated action

Checked 2027-01-01 against the [Zig build system guide](https://ziglang.org/learn/build-system/) and the installed release sources, [0.16.0 build runner](https://codeberg.org/ziglang/zig/src/tag/0.16.0/lib/compiler/build_runner.zig) and [0.17.1 Maker](https://codeberg.org/ziglang/zig/src/tag/0.17.1/lib/compiler/Maker.zig).

Gust [reports a pass](../../internal/app/trace.go) before the shim executes Zig. On the [Capstone graph](https://github.com/allyourcodebase/capstone/blob/d4e27853155e7b52605100aa4b63ad7865cceffc/build.zig) with dynamic linking, the `cstool` pass reported zero milliseconds. Zig's `--summary all` reported 108 ms for that executable. The [Gifsicle graph](https://github.com/allyourcodebase/gifsicle/blob/76e9f4c4ecbc37bc1d42be91be6d2e571249ade9/build.zig) exposed a different cause, an unsupported versioned shared object argument.

Both runners truncate successful step durations to whole units from nanoseconds through minutes. Treat 108 ms as at least 108 ms and less than 109 ms. A reused dependency can appear repeatedly in the tree. Only a unique timed compile line can be attributed to a named pass. Step times can overlap and include any work before delegation.

The compiler clocks in [0.16.0](https://codeberg.org/ziglang/zig/src/tag/0.16.0/lib/std/Build/Step.zig) and [0.17.1](https://codeberg.org/ziglang/zig/src/tag/0.17.1/lib/compiler/Maker/Step.zig) start at the compiler update after prerequisites. A `diffoscope` comparison of two clean plain Capstone builds found identical shared libraries but different 32-hex cache IDs in the ELF `DT_RUNPATH` for `cstool`, even with one job and a fixed `SOURCE_DATE_EPOCH`.

### Archive paths

Checked 2027-01-01 with Zig 0.16.0 and 0.17.1. The [GNU ar manual](https://sourceware.org/binutils/docs/binutils/ar-cmdline.html) describes member paths and the archive index. Inspecting the generated static library with `ar tv` showed a relative `.zig-cache/o/…` member in a local build. On simulated workers Zig wrote the absolute per-job cache path into the archive when that cache was outside the compile directory. This changes both the member name and the index offset. The worker must keep its private library cache inside the staged tree and separate from every staged input.

### Build runner

| Finding | Source | Implication |
| --- | --- | --- |
| 0.16+ unpacks packages into `zig-pkg/` beside `build.zig` (global cache keeps archive only) | [0.16 notes](https://ziglang.org/download/0.16.0/release-notes.html) | Cached as normal project files (**tested**) |
| Zig allows editing `zig-pkg/` and reuses dirs without content checks | 0.16 notes, 0.17.1 Maker | Hash every file; dir name proves nothing |
| `-j` caps steps, not per-compiler threads; Zig backends parallelize while LLVM serializes analysis/codegen/link | [0.17.1 source](https://codeberg.org/ziglang/zig/src/tag/0.17.1/src) | Raising `-j` multiplies threads; backends differ in slot weight |
| `--maxrss` defaults to total RAM and counts only annotated steps | Maker source | Zig does not prevent client OOM |
| Debug info embeds absolute module paths | Compiler source | Compare debug builds at identical paths |
| 0.17 builds its runner once per Zig install (independent of `build.zig`) | [0.17 notes](https://ziglang.org/download/0.17.0/release-notes.html) | Safe to memoize runner per install |
| `zig build --listen=-` (editor protocol) and `--watch` (incremental) | 0.17 notes | Pass through to Zig |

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

Checked 2027-01-01 against [Go's copy contract](https://pkg.go.dev/io#CopyBuffer) and the installed Go 1.27.5 source. An [os.File](https://pkg.go.dev/os#File.WriteTo) source can bypass the buffer supplied to `io.CopyBuffer`. A [limited reader](https://pkg.go.dev/io#LimitReader) exposes only reads and can cap verification at the expected size plus one byte, detecting both short and oversized inputs. Go's default copy loop otherwise allocates up to 32 KiB per limited copy.

On the 0.10.0 [output benchmark](../../internal/store/restore_test.go), copy plus hash of 12.6 MB allocated 34,670 bytes per iteration. Sampling allocations with `go tool pprof -alloc_space` also showed two maps on settled hits, one for decoding the note and one to rebuild it even when no file needed hashing.

- [ioctl_ficlonerange](https://man7.org/linux/man-pages/man2/ioctl_ficlonerange.2.html) is atomic vs writers (supported on Btrfs/XFS/some NFS, not ext4): try clone → hash clone → rename; fall back to copy on error.
- Go 1.27.5 uses `copy_file_range` only on direct copies (not while hashing).
- macOS `clonefile` requires a new path and copies attributes (reset permissions after).

## Not verified

Cross-host Zig byte determinism; whether cleaning Zig's cache removes the 0.17 runner; icecream's 70% threshold in source (README only).
