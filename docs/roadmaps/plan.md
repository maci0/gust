---
kind: roadmap
topic: build acceleration
audience: users, contributors
---

# Gust implementation plan

Gust means **Give Us Spare Threads**. Prefix a normal command with `gust`. Preserve the project's build graph, compiler, linker, targets, flags, exit status, diagnostics and tests. Reuse successful compilations locally. Schedule independent misses on trusted Sortie workers and recover locally if a machine disappears. Keep the tool useful with zero workers. Zig comes first.

## Work queue

Use `make plan` at the start of work, after each checkpoint and after restoring context. Pick the next open item, update its code, tests and documentation together, then commit and push that unit. Keep going through the queue after releasing. The checkboxes below are the durable state of this implementation, including work in the current session. Mark an item complete only with linked evidence. Record a blocked dependency alongside the affected item and continue independent work.

### 1. Compiler boundary and correctness

- [x] **Language split**. Use one small universal Zig shim for every frequent invocation and a Go coordinator and worker in one release binary. Retain a Go fallback. The [boundary decision](../decisions/0001-compiler-boundary.md), [language decision](../decisions/0002-implementation.md) and [eight measured combinations](../reports/engines.md) explain the split.
- [x] **Zig first**. Intercept `gust zig build`, direct compile, test and run commands on 0.17.1 and 0.16.0. Keep the build runner local. Verify graph dependencies, cache invalidation, native execution, error status and cross-target artifacts in [real compiler checks](../cookbook/verification.md).
- [x] **Verified input and output cache**. Key compiler identity, target, options, imports and embedded files. Stage complete outputs, validate hashes, discard overlapping edits and pass unsupported work to Zig. See [architecture](../architecture/build.md) and [the fleet fixture](../cookbook/fleet.md).
- [ ] **Project coverage**. Exercise a larger multi-module Zig project with generated sources, tests, a library and consumer, and independent artifacts. Compare with a direct build. Track exact accelerated and deferred actions, edits, deleted outputs, diagnostics, paths with spaces, concurrency and foreign object formats.

### 2. Sortie distribution

- [x] **Enrollment and placement**. Use [Sortie shell sessions](../cookbook/sortie.md) locally or over SSH. Persist explicit enrollment. Test four VMs, matching toolchains, client hits without connections, worker hits, lost workers, errors and AArch64 in [the fleet suite](../cookbook/fleet.md).
- [x] **Bootstrap**. Queue the toolchain handshake. Hash the worker and compress only on request. Check binary integrity, frame boundaries and replacement during upload in [transport tests](../../internal/fleet/transport_test.go).
- [ ] **Cross-build connections**. Reuse verified standard streams across separate commands, with private local control, no public listener, bounded idle lifetime and explicit one-shot mode. Revalidate stale connections and compiler changes. Exercise interruption, competing clients, expiry, gateway loss, cleanup and zero contact on client hits. Report local connection state and let operators disconnect without releasing VMs.
- [ ] **Efficient transfers and routing**. Avoid redundant upload, download, compression and verification work. Check distinct input and output digests, corrupted caches, bounded memory, queue cancellation and recovery under concurrent jobs. Measure cold setup, hot connection reuse, placement, wire bytes and misses separately on all assigned workers.
- [ ] **Operational path**. Make it easy to configure, preflight, use, diagnose and disable an explicitly trusted pool. Include agent-readable enrollment and per-build results. Verify a new installation end to end with the same commands users run. Never provision or release infrastructure as a side effect of a build.

### 3. Performance and resource use

The stretch targets are **10,000× lower wall time** and **99% lower resource use**. Always name the comparison, workload and resource. A faster microbenchmark cannot establish a faster build. A cache hit that sends zero bytes says nothing about peak memory. Publish the actual ratios, including regressions and misses. Never trade away source checks, diagnostics or tests to meet a number.

- [ ] **Go 1.27**. Follow the [Go adoption checks](go.md). Keep the latest verified stable patch in sync across source, tests and release artifacts. Cover compiler defaults, JSON, timers, leak checks, portable CPU features and platform requirements.
- [ ] **Zig startup**. Measure compiler discovery, native CPU probing, fingerprint scans, Maker, shim dispatch and parallelism separately. Check exact target and CPU feature parity on both supported lines. Preserve cold builds and cache invalidation after changing the compiler or its library.
- [ ] **Hot cache**. Profile hashing, source scanning, manifest handling, staging and restoration. Reduce repeated reads, allocations and writes. Verify digest corruption, concurrent edits, symlinks, hard links, mismatched modes, deleted files and output isolation. Never use a writable hard link into the cache.
- [ ] **SIMD**. Compare scalar and hardware-accelerated scans with boundary, Unicode, malformed-input and randomized equivalence tests. Check native SHA and compression performance using the [codec harness](../reports/codecs.md). Ship portable fallbacks and record why a measured candidate was kept or rejected.
- [ ] **Resource evidence**. Run alternating paired comparisons with a released baseline, ordinary compilers and candidate. Cover cold, warm, edited and distributed builds. Measure elapsed and CPU time, peak resident memory, disk I/O, allocation counts and transfers where available. Save sanitized results with hardware, versions, sample counts and limits.

### 4. Make, CMake, Ninja, C and C++

- [x] **Transparent delegation**. Reuse available ccache, sccache and distcc through `gust make`, `gust cmake`, `gust ninja` and direct compilers. Preserve explicit launchers, nested builds and cache settings. See [traditional verification](../cookbook/traditional.md#verify-the-integration) and [timings](../reports/delegation.md).
- [x] **distcc on Sortie**. Keep distccd on one-shot standard streams. Verify matching C and C++ compilers, actual remote execution, header edits and replay in [the distcc suite](../cookbook/distcc.md).
- [ ] **Direct C and C++ workers**. Handle eligible compile-only commands with original sources, local headers, exact compiler and target, options and dependency outputs. [Preprocessed bytes alone can change code or diagnostics](../reports/cpp-preprocessing.md). Compare native and cross-target results, edited and missing headers, output paths, warnings, compiler errors and local retry. Keep unsupported invocations local.
- [ ] **Faster C and C++ linking**. Measure installed linker options end to end. Preserve the project default and explicit selections. Offer verified opt-in acceleration where compatible, trace the choice, check native outputs, symbols, libraries and failure handling, and leave unsupported cross links untouched.

### 5. Cargo and Rust

- [x] **Compiler wrapper**. Select sccache for `gust cargo` and `gust rustc` where appropriate. Preserve explicit wrappers and incremental builds. Verify with [installed tools](../cookbook/traditional.md).
- [ ] **Direct Rust workers**. Keep Cargo in charge. Key compiler identity, target, edition, features, flags, crate inputs, generated files, environment dependencies and external libraries. [Dependency info alone is incomplete](../reports/rust-inputs.md). Preserve metadata, libraries, dep-info and diagnostics. Keep build scripts, procedural macros and unverifiable inputs local. Compare real multi-crate cold builds, replay, dependency edits, failed compiles and worker loss.

## Release readiness

- [ ] **Install and update**. Verify `make install`, custom directories, a binary-only installation, version checks, atomic updates, pinned rollback, invalid packages and preservation of a working installation. Support offline releases and authenticated downloads. Follow [the release process](../../RELEASES.md).
- [ ] **Diagnostics and cache care**. Show tools, versions, shim, configuration and capabilities without a network request. Offer stable machine-readable output, actionable errors and a way to inspect, verify and bound local cache usage. Protect other projects and active outputs. Test corrupt records and interrupted maintenance.
- [ ] **Human and agent experience**. Put quick start first in a polished README. Provide a command reference, useful aligned help, examples, shell completion, troubleshooting and a copyable agent workflow. Document local and gateway Sortie flows, prerequisites, privacy, direct and delegated routes, cache limits and how to verify actual execution.
- [ ] **Release checks**. Test from a clean tagged checkout. Check native behavior and inspect foreign artifacts, checksums and provenance for all four Linux and macOS targets. Reproduce local, staging and live checks. Publish and verify the exact downloaded assets, then check the installation and update path. Record any hosted checks blocked by infrastructure.

## Rules for every task

- Start with [AGENTS.md](../../AGENTS.md). Apply [reusable tooling](../../AGENTS.md#reusable-tools-first) and [deterministic automation](../../AGENTS.md#deterministic-automation-is-the-default) to every task, subtask, release and benchmark. Reuse maintained tools. Add deterministic checks wherever possible. Timings are evidence, never correctness gates.
- Run [headlessly](../cookbook/headless.md) from the first command, including delegated work. No desktop windows or Wine. Inspect foreign binaries without executing them. Only use headless Gamescope if a compositor is essential.
- Only use explicitly allocated `gust-` sessions. Respect active fleet, time and delegation limits. Launch serially when authorized. Keep durable results locally. Never transfer credentials, personal details, an entire checkout or the launcher environment.
- Every change updates its authoritative docs and tests. Check the trace and artifacts. Work through the outstanding items even after a successful milestone. Commit and push tested changes frequently and cut verified releases. Keep [the documentation index](../INDEX.md), [changelog](../../CHANGELOG.md) and this list current.
