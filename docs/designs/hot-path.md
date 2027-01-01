---
kind: design
topic: reducing time, CPU, memory and I/O per build
audience: contributors
status: in progress
---

# Make the hot path do less

## Goal

Move toward 10,000× faster and 99% fewer resources by eliminating unnecessary work first, then optimizing what remains, without weakening any verification check.

## Current behavior

Warm-build costs on the dev workstation with Zig 0.17.1 ([native.md](../reports/native.md), [shim.md](../reports/shim.md)):

| Step | Frequency | Cost |
| --- | --- | --- |
| `zig env` + CPU query | Once after change (Linux) | 5.2 ms |
| Toolchain fingerprint | Once/build | 1.3 ms |
| Build runner lookup | Once after change (Linux) | 4.9 ms |
| Zig build runner | Once/build | Outside Gust |
| Compiler shim | Per action | 0.28 ms |
| Read/scan/hash 300 sources (5 MB) | Once/file/build | 7.3 ms |
| Re-check 300 shared sources | Per further action | 1.4 ms |
| Read action record | Per action | Unmeasured separately |
| Restore 12.6 MB output | Once/change | 9.7 ms |
| Verify unchanged output | Per action | 0.008 ms |

Warm single-object build: [~3.9 ms](../reports/startup.md) (was 8.4 ms in 0.6.0); four executables: ~8.9 ms (was 15.5 ms).

## Design

### 1. Hash each source once per build

**Implemented** ([shared.go](../../internal/zig/shared.go)). Per-build table keyed by `(realpath, dev, ino, size, mode, mtime, ctime)` caches SHA-256 and imports, deduplicating concurrent reads (300-source follow-up actions: 7.3→1.4 ms, 5.9→0.65 MB allocs). Files with ctime <2 s always re-read; the [post-compile check](../architecture/build.md#delivering-a-compiler-reply) always rehashes directly.

### 2. Remember compiler discovery

**Implemented on Linux** ([startup.go](../../internal/zig/startup.go)). Memoizes `zig env`/CPU/target (keyed by compiler identity, `HOME`, `XDG_CACHE_HOME`, `ZIG_*`, kernel release/version, boot ID, CPU model/features, `/usr/bin/env`, dynamic linker/cache, and libc—which sets the target triple like `gnu.2.44`) and Zig 0.17 runner path (plus lib fingerprint). Requires the lib dir next to the compiler and an unchanged runner stat; skips memoization if `ZIG_LIB_DIR` is set, paths are relative, files changed within 2 s, or compiler is a wrapper script. macOS always queries (would require `hw.optional`/`machdep.cpu`).

### 3. Check the toolchain faster

**Implemented.** Parallelizes metadata walks across up to 8 dirs (2.6→1.3 ms). Must always walk (dir mtime does not catch nested file edits).

#### Cold toolchain fingerprints

Preserve both [0.10.1 byte streams](../research/zig-and-scheduling.md#cold-toolchain-identity), including pure Zig exclusions, the full C library, file sizes and ordering. Keep both memo formats and action keys. Use the sorted entries from each parallel directory read in depth-first order. Format metadata into reusable scratch space. Join absolute file paths only when opening or visiting files.

On a miss, hash the observed files and check exact read lengths. Walk again before publication and reject a changed compiler, file set or metadata. A pure Zig miss can also save the SHA-256 state just after reading the compiler. Keep this state private to the current build. Resume a full-library miss from a clone only for the same settled compiler path, device, inode, size, mode, mtime and ctime. If cloning is unavailable, the compiler is recent or any stamp differs, hash from scratch. Never persist intermediate state or infer a full-library result from the pure result.

For a compiler larger than 1 MiB, [overlap reading with hashing](../research/zig-and-scheduling.md#cold-toolchain-identity) using two 256 KiB halves of one buffer and an unbuffered channel. Feed SHA-256 in file order, drain the reader before closing the file and reject read errors or length changes. Reuse the buffer for library files. Small compilers and resumed streams keep the 128 KiB sequential path.

Open nonblocking so a substituted FIFO cannot stall the walk. Refuse final-component symlinks for library files and preserve compiler symlinks. Match each opened file against the observed stamp before reading and cap the read at the observed length plus one byte. A different stamp, short read, extra byte or failed final walk prevents publication.

Check both keys against an independent sequential walk. Exercise changes, unreadable inputs, malformed memos, fallback and concurrent lookups. Measure fresh stores, clean restores and edits separately with a fixed Zig global cache. Verify output bytes and traces before reporting timings.

### 4. Skip outputs that are already correct

**Implemented** ([restore.go](../../internal/store/restore.go), [outputs.md](../reports/outputs.md)). Hashes existing project-cache outputs once, records metadata in project-cache `gust` notes, and leaves matching files untouched; any mismatch restores and verifies all action outputs.

### 5. Clone instead of copying

**Implemented on Linux** ([clone_linux.go](../../internal/store/clone_linux.go)). Reflinks into a temp file, hashes it, and renames (Btrfs/XFS); falls back transparently to copy on any error (never guesses by filesystem name; macOS still copies; never uses hard links).

### 6. Smaller costs

Single-open action record reads, bounded buffer reuse, and lazy worker/wrapper startup.

For [verified file copies and hashes](../research/zig-and-scheduling.md#copying-files), lend each operation a private 32 KiB buffer. Keep up to eight idle buffers per process (256 KiB). When none is available, use Go's smaller limited copy for inputs below 4 KiB and allocate a new buffer otherwise. Retain no input lengths, hashes or validity decisions. A short input, an extra byte or a hash mismatch must still fail before publication. Check lowercase hexadecimal keys without allocating decoded hashes. For one already verified, matching output, avoid building another note map or joining the path again. See [measured costs](../reports/outputs.md#verification-allocations-after-0100).

## SIMD

**Implemented for Zig source scanning** (~42× over original loop; [scanner.md](../reports/scanner.md), [decision 0004](../decisions/0004-simd-scanner.md)). Go stdlib already accelerates SHA-256 and byte search; profile before adding new SIMD paths and always keep portable fallbacks + reference tests.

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

None; `--trace` reports per-step startup totals.

## Failure handling

Corrupt/missing memoized data counts as absent; wrong values trigger existing mismatch fallback to plain Zig; writes use atomic rename.

## Implementation steps

1. Add per-step trace timings and benchmarks for each table row.
2. ~~Share source hashes per build.~~ Done.
3. ~~Skip correct outputs + Linux cloning.~~ Done.
4. ~~Linux discovery memoization + invalidation tests.~~ Done.
5. ~~Parallel toolchain walk.~~ Done.
6. Improve transfers.
7. Re-profile for further vector candidates.

## Checks

Mid-build shared-source edit (same size, restored mtime); single-factor invalidation (compiler, lib file, `ZIG_*`, cwd, CPU features, deleted Zig runner); output content/mode/symlink/delete changes; mutating restored outputs leaves cache intact (clone + non-clone FS); identical keys/outputs on both supported Zig versions.

## Measurement

Paired comparisons via [compare-builds.py](../cookbook/verification.md#compare-two-gust-revisions), extended to record user/sys CPU, peak RSS, read/write bytes, and process count; publish non-wins too.

## Out of scope

Modifying Zig, skipping post-compile input checks, memory-only caches.

## Limits

New compilations cannot finish faster than the compiler itself; huge speedups apply only where cache hits skip compilation and must state workload/baseline.

## Open questions

- What fraction of warm builds is Zig's own runner (Gust's floor)?
- Is a long-lived coordinator worthwhile after step 4 vs added state complexity?
