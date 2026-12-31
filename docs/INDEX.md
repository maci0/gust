---
kind: index
topic: gust
audience: users, operators, contributors
---

# Gust documentation

| Task | Page |
| --- | --- |
| Run a complete example | [Quick start](../README.md#quick-start) |
| Wrap Make, CMake, Ninja, Cargo and compiler drivers | [Traditional compiler tools](cookbook/traditional.md) |
| Choose a command or interpret a trace | [CLI contract](contracts/cli.md) |
| Follow a build from the client to an installed file | [Build architecture](architecture/build.md) |
| Understand why work is split by compiler invocation | [Decision 0001](decisions/0001-compiler-boundary.md) |
| Understand the language split | [Decision 0002](decisions/0002-implementation.md) |
| Keep tests off the desktop, including cross-compiles | [Headless checks and Gamescope](cookbook/headless.md) |
| Set up trusted Sortie workers | [Sortie setup](cookbook/sortie.md) |
| Route C and C++ cache misses to the same machines | [distcc over Sortie](cookbook/distcc.md) |
| Verify worker distribution and recovery | [Fleet verification](cookbook/fleet.md) |
| Verify reproducible builds (`SOURCE_DATE_EPOCH`, `BUILD_PATH_PREFIX_MAP`, `diffoscope`) | [Reproducible builds](cookbook/reproducible-builds.md) |
| Test a change and reproduce a cache hit | [Verification](cookbook/verification.md) |
| Compare a Zig shim with the Go executable | [Compiler shim measurements](reports/shim.md) |
| Compare all eight Go and Zig combinations | [Component and network measurements](reports/engines.md) |
| Compare warm Make and Cargo dispatch | [Shared compiler shim measurements](reports/delegation.md) |
| Check whether preprocessed input is enough for C or C++ | [Preprocessing counterexamples](reports/cpp-preprocessing.md) |
| Check the inputs and outputs a native Rust worker would need | [Rust dependency and artifact checks](reports/rust-inputs.md) |
| Compare toolchain verification costs | [Toolchain measurements](reports/toolchain.md) |
| Compare hashing and gzip for compiler inputs and outputs | [Transfer measurements](reports/codecs.md) |
| Measure Protocol v2 wire byte reduction (99%+) | [Wire transfer measurements](reports/wire.md) |
| Compare current behavior with the plan | [Roadmap](roadmaps/plan.md) · [Target projects](roadmaps/target-projects.md) · [Changelog](../CHANGELOG.md) |
| Rehearse a tagged build or install an asset | [Release guide](../RELEASES.md) |
| Change Gust or its documentation | [Contributor instructions](../AGENTS.md) |

## Where a new fact belongs

A cookbook gives a repeatable procedure and a way to check it. A contract defines externally visible behavior. Architecture maps running code to the files that implement it. A decision records a choice and its consequences. Preserve accepted decisions and supersede them with a linked record when needed. Reports keep dated evidence and reproduction details. Roadmaps track future work separately from shipped behavior.

Every page under `docs/` carries `kind`, `topic` and `audience` metadata. Link to the page that owns a fact rather than keeping multiple copies in sync.
