---
kind: roadmap
topic: build acceleration
audience: users, contributors
---

# Gust implementation plan

The goal is **Give Us Spare Threads**. A developer prefixes an ordinary build with `gust`. The project retains its dependency graph, compiler flags, diagnostics, test execution and choice of target. A verified cache hit can satisfy an action locally. Independent misses can use trusted workers. Unsupported work and failed connections must still allow the original build to run.

## Architecture to preserve

Ship a single executable with a small universal **Zig shim** and a **Go coordinator and worker**. The shim is the entry point for frequent compiler invocations. The Go launcher chooses routes, manages the cache and schedules jobs. Each project's compiler still produces the code. See [why the boundary is one compiler invocation](../decisions/0001-compiler-boundary.md) and [why the languages are split](../decisions/0002-implementation.md).

## Verified foundation

| Capability | Evidence |
| --- | --- |
| Zig 0.17.1 and 0.16.0 first | [Compiler checks](../cookbook/verification.md) for cold builds, warm builds, edits, execution and cross targets |
| Native Zig distribution on Sortie | [Four-worker verification](../cookbook/fleet.md) for placement, client and worker hits, AArch64 ELF files, test execution, fallback and errors |
| Reproducible builds ([reproducible-builds.org](https://reproducible-builds.org/)) | [Specification package](../../internal/repro/repro.go), `gust-zig-v4` `SOURCE_DATE_EPOCH` keying, worker env isolation, and [`reprocheck`](../cookbook/reproducible-builds.md) |
| Make, Ninja, CMake and Cargo delegation | [Installed tools](../cookbook/traditional.md) for C, C++ and Rust cache hits and a localhost distcc check |
| C and C++ on Sortie through distcc | [Opt-in transport](../cookbook/distcc.md) tested with a matching toolchain on four VMs, including cache replay and header invalidation |
| Go and Zig choice | [All eight combinations](../reports/engines.md) measured on five hosts, with separate live transport comparisons |

## Delivery order

1. **Keep Zig working.** Verified offline and on four VMs. The [toolchain handshake](../architecture/build.md#worker-lifecycle) now overlaps Sortie startup. A ready worker must match the compiler fingerprint before receiving project inputs.
2. **One shim across compilers.** Implemented and tested. [One embedded Zig executable](../architecture/build.md#one-shim-for-several-compilers) handles the Zig protocol, C and C++ compiler names and Cargo's Rust compiler wrapper. Go chooses a backend once per build. Source builds retain a fallback.
3. **Integrate build drivers.** Make, Cargo, CMake and Ninja have [headless smoke coverage](../cookbook/traditional.md#verify-the-integration). The suite checks ccache, distcc and sccache delegation, explicit wrappers, compiler paths, recursive builds and user cache settings. Gust starts no public listener.
4. **Measure and release.** The [delegation comparison](../reports/delegation.md) includes direct cache use, the earlier wrapper routes and the combined shim. Verify exact argument delivery, standard streams, exit codes, no recursion, cache hits, invalidation and working outputs before release.
5. **Extend direct Sortie distribution to C and C++.** First identify eligible compile-only actions, compiler identity, target, headers and dependency outputs. [Preprocessed bytes alone can hide diagnostics or change generated code](../reports/cpp-preprocessing.md). Keep linking local. Require cross-target checks, header invalidation, matching results and failure recovery before claiming support.
6. **Extend direct Sortie distribution to Rust.** Keep Cargo in charge of the graph. [Dependency files omit inputs and can exist after failure](../reports/rust-inputs.md). Account for crate inputs, compiler identity, features, environment, generated files, metadata and multiple outputs. Keep unverified build scripts and procedural macros local. Check a real multi-crate project, incremental changes and failure paths before enabling a route.

External caches retain their own storage. The optional distcc transport reuses the enrolled machines. A native C or Rust worker would also need to understand those compilers' input and output semantics. The [CLI contract](../contracts/cli.md) and [changelog](../../CHANGELOG.md) describe what is available now.

## Release readiness

Each milestone below needs a repeatable check. A release is a checkpoint. Keep working through the open items after publishing one.

| Work | Acceptance check |
| --- | --- |
| Reuse trusted Sortie connections across builds | Two separate builds share a verified worker, local hits need no session, and cancellation, stale connections, compiler changes and idle cleanup are covered. Operators can inspect and close local connections without touching the VMs. |
| Reduce startup, CPU time, memory and disk writes | Compare paired cold builds, warm builds and edits against a released binary. Verify the artifacts, cache keys, worker placement and error paths. Record wall time and resource counters separately. Keep hardware-specific optimizations only when measured. |
| Simplify installation and upgrades | Install from source or a verified asset, check for upgrades, update atomically and preserve the working executable on any verification failure. Test with an isolated install directory. |
| Support people and coding agents | Provide an offline diagnostic, predictable machine-readable output, cache inspection and maintenance, command help and a short README path from install to a verified distributed build. |
| Complete the compiler integrations | Use the checks for steps 5 and 6 above, including realistic projects, a disconnected worker and real Sortie runs. Publish the precise eligibility rules alongside the working commands. |
| Verify and accelerate notorious real-world builds | Build and notably speed up 10 flagship targets (LibreOffice, X11, the Linux kernel, WebRTC, Chromium, Firefox, LLVM, GCC, `rustc`, and Zig) plus 40 additional targets (50 total) tracked in [target projects](target-projects.md), proving correct outputs, cache invalidation, and trace-verified worker placement headlessly. |
| Pass the unmodified Linux From Scratch build | Run the full [Linux From Scratch capstone](target-projects.md#ultimate-test-unmodified-linux-from-scratch) transparently with no recipe edits, strict cross-stage/chroot cache isolation, passing LFS sanity checks, and trace-verified acceleration against an unwrapped baseline. |

## Rules for every task

- Start from the [contributor instructions](../../AGENTS.md). Carry [reusable tooling](../../AGENTS.md#reusable-tools-first) and [deterministic checks](../../AGENTS.md#deterministic-automation-is-the-default) into each subtask. Extend maintained scripts and fixtures. Automate every repeatable pass or fail condition.
- Run [headlessly](../cookbook/headless.md) from the first command. Inspect foreign binaries without executing them. Use Gamescope's headless backend only when a compositor is necessary.
- Use only the currently assigned `gust-` sessions, within the current allocation. Keep results locally. Never transfer credentials, the whole checkout or the launcher environment. Use [the Sortie guide](../cookbook/sortie.md) for enrollment.
- Verify behavior before measuring speed. Record what was timed, the baseline, sample counts and limitations. Check the trace for unexpected fallback. A faster incorrect result fails.
- Update documentation as behavior changes. Commit and push scoped units. Follow the [release guide](../../RELEASES.md) for frequent verified releases. Record any unfinished step here when handing off.
