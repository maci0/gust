---
kind: design
topic: reducing time, CPU, memory and I/O per build
audience: contributors
status: in progress
---

# Make the hot path do less

## Goal

The owner's targets are 10,000× faster and 99% fewer resources. The way to approach them is to **remove work**, then speed up what is left. No check may be weakened to improve a number.

## Current behavior

This is the known cost of a warm build on the development workstation with Zig 0.17.1. The figures come from the [startup](../reports/native.md) and [shim](../reports/shim.md) reports.

| Step | Runs | Cost |
| --- | --- | --- |
| Compiler discovery: `zig env` and the CPU query together | Once after a change on Linux | 5.2 ms |
| Toolchain fingerprint | Once per build | 1.3 ms |
| Locating the build runner | Once after a change on Linux | 4.9 ms |
| Zig's own build runner | Once per build | Not under Gust's control |
| Compiler shim | Once per action | 0.28 ms |
| Reading, scanning and hashing 300 sources, 5 MB | Once per file and build | 7.3 ms |
| Checking the same 300 sources for a further action | Once per action | 1.4 ms |
| Reading the action record | Once per action | Not measured separately |
| Restoring a 12.6 MB output | Once per change | 9.7 ms |
| Checking that output | Once per action | 0.008 ms |

A warm build of one object takes [about 3.9 ms](../reports/startup.md) in total, and four executables take about 8.9 ms. Version 0.6.0 needed 8.4 and 15.5 ms.

## Design

### 1. Hash each source once per build

**Implemented** in [shared.go](../../internal/zig/shared.go). Several actions often share source files, and each used to read, scan and hash its own copy.

The coordinator keeps a table for the length of the build. The key is the real path, device, inode, size, mode, modification time and change time. The value is the SHA-256 and the list of imports. Actions that need the same file at the same time share one read. In a benchmark with 300 sources, planning a further action fell from 7.3 to 1.4 ms and from 5.9 to 0.65 MB of allocations. Most of the rest is checking each path for symbolic links.

A file whose change time is less than two seconds old is always read again, because a second edit could leave the timestamp unchanged on a coarse file system. The [final input check](../architecture/build.md#delivering-a-compiler-reply) after a compilation never uses the table. It hashes every input again.

### 2. Remember compiler discovery

**Implemented for Linux** in [startup.go](../../internal/zig/startup.go). Gust stores the answers of `zig env`, the CPU query and the runner lookup in the client cache.

| Remembered value | Key |
| --- | --- |
| `zig env`, CPU and target | Compiler path and file identity. `HOME`, `XDG_CACHE_HOME` and every `ZIG_*` variable. Kernel release and version, boot ID, and the kernel's CPU model and feature list. Identity of `/usr/bin/env`, the dynamic linker, its cache and the C library |
| Build runner | All of the above and the library fingerprint. Zig 0.17 builds the runner once per installation, independent of `build.zig` |

- **The C library matters** because the native target names its version, such as `gnu.2.44`. Zig finds it by following `/usr/bin/env`.
- **A virtual machine can change processors without a reboot**, which is why the feature list is part of the key.
- **A remembered library must still be the one Zig finds first**, directly next to the compiler.
- **A remembered runner must still exist** with the same size and timestamps. Zig can delete it when its cache is cleaned.

Gust asks Zig as before if `ZIG_LIB_DIR` is set, a path setting is relative, any of these files changed within two seconds, or the compiler is a launcher script. Zig 0.16 has no separate runner lookup.

macOS always asks. Its key would need the `hw.optional` and `machdep.cpu` system values.

### 3. Check the toolchain faster

**Implemented.** The fingerprint walk reads the metadata of every relevant library file, with up to eight directories at once. That took it from 2.6 to 1.3 ms. A directory's timestamp does not change when a file inside it is edited, so it cannot replace this check. Never remember the result without the walk.

### 4. Skip outputs that are already correct

**Implemented** in [restore.go](../../internal/store/restore.go), with [measurements](../reports/outputs.md). Before restoring, Gust checks whether the project's cache already holds the right files. It hashes them once and writes a note with their metadata to `gust` in the same cache. While the metadata stays the same, later builds leave the files alone. If anything differs, all files of that action are restored from the client cache and verified.

### 5. Clone instead of copying

**Implemented for Linux** in [clone_linux.go](../../internal/store/clone_linux.go). Btrfs, XFS and some network file systems can share a file's data without copying it. Gust clones into a temporary file, hashes the clone, then renames it into place. That checks the exact bytes the build receives.

**Never depend on the file system.** Clients, virtual machines and pods differ, and ext4 and most container file systems cannot clone. Gust tries, and copies as before on any error, instead of guessing from the file system's name. Steps that every machine needs, such as leaving correct outputs in place, must work with plain files and metadata.

macOS still copies. A clone there needs a different call, and permissions set afterwards.

Hard links are never used, because a later write to the output would change the cache.

### 6. Smaller costs

- Read an action record with one open file and no intermediate copies.
- Reuse buffers between actions, but release large ones.
- Start worker and wrapper code only when a build needs it.

## SIMD

**Implemented for the source scanner.** Go 1.27's vector package made it about 42 times faster than the original loop, which cost 21 times more than hashing the same files. See the [report](../reports/scanner.md) and [decision 0004](../decisions/0004-simd-scanner.md).

Go's standard library already uses hardware SHA-256 and vector code for byte search. No other custom loop in Gust reads file contents byte by byte. Look for new candidates in a profile, not by guessing. A faster version always keeps a portable fallback and the original as its test reference.

## Transfers

Reuse at most two transfer buffers per process for reads and delta reconstruction, each capped at 16 MiB. Read the entire expected file and check EOF on every use. The pool owns only spare capacity and conveys no trust in previous bytes. Return buffers only after all readers, including background digest checks, finish.

Measure the [full round trip](../reports/wire.md#sender-and-receiver-together) on real Zig outputs. Overlap independent checks on large buffers. Join every check before sending a frame or publishing a file. Limit extra work to one additional goroutine per direction and measure one-core and multicore results separately.

Sibling outputs can share one base. Keep at most one anchor index per connection, keyed by the verified base digest and size. Keep no file contents in the index. Read and verify both files on each send, including after a cache change. Measure first-use and reused-index framing separately.

On a worker hit, keep up to 16 MiB of verified output bytes until the client chooses which files to fetch. Send the same bytes that passed verification. Release them when the request ends. A miss or corrupt hit must discard every snapshot before compilation. Larger files keep the existing streaming and verification paths.

For incremental outputs, compare aligned spans before indexing the base. Try the verified base before whole-file compression. Skip compression when the patch including its SHA-256 header beats the minimum possible DEFLATE size. Otherwise stop compressing once the compressed bytes reach the competing size. Keep the same decoder, frame format and integrity checks. Measure sender framing and reconstruction separately.

A debug object can be ten times larger than the source that produced it, so the download dominates remote builds.

1. Avoid the transfer by [compiling where it finishes first](scheduling.md).
2. Announce output hashes first. The client then requests only the files it lacks.
3. Send several small files without waiting for each reply.
4. Verify the toolchain of a reused session together with the first action. This saves one round trip of 0.24 seconds.
5. Compare compression levels on real outputs and links with the [transfer benchmark](../reports/codecs.md).

## Settings

None. These changes should work without the user knowing about them. `--trace` reports the total for each startup step, so a slow build can be explained.

## Failure handling

A damaged, missing or unreadable remembered value counts as absent. A remembered value that later proves wrong ends in a mismatch that Gust already detects, and the original compiler runs. Two builds that write the same value use an atomic replacement, so readers see one complete version.

## Implementation steps

1. Add per-step timing to the trace and a benchmark for each step in the table. This provides the missing figures.
2. ~~Share source hashes within a build.~~ Done.
3. ~~Skip correct outputs, then add cloning.~~ Done, with cloning on Linux.
4. ~~Remember discovery, with invalidation tests.~~ Done on Linux.
5. ~~Walk the toolchain in parallel.~~ Done.
6. Improve transfers.
7. Profile again and look for further vector candidates.

## Checks

- Edit a shared source during a build, with the same size and a restored modification time. Gust must notice.
- Replace the compiler, a library file, a `ZIG_*` variable, the working directory and the CPU feature list one at a time. Each must invalidate exactly the values that depend on it.
- Delete the runner from Zig's cache between builds.
- Change an installed output by content, permissions, symlink and deletion.
- Write to a restored output. The cache must stay intact, on a file system with cloning and one without.
- Both supported Zig versions give identical action keys and outputs before and after each step.

## Measurement

Compare each change with the previous commit in alternating pairs, using the [comparison tool](../cookbook/verification.md#compare-two-gust-revisions). Extend it to record user and system CPU time, peak memory, bytes read and written, and process count. Publish every result, including changes that did not help.

## Out of scope

Changing Zig itself, skipping the final input check, and keeping build results only in memory.

## Limits

A build that needs a new compilation takes at least as long as that compiler process. Gust can only run such processes in parallel or avoid them. Very large ratios are possible only where a cache hit replaces a long compilation, and reports must name that comparison.

## Open questions

- How much of a warm build is Zig's own runner? That is the floor for Gust.
- Is a long-lived coordinator worthwhile after step 4? It would save process startup but add state to manage.
