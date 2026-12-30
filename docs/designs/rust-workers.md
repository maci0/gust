---
kind: design
topic: native Rust workers
audience: contributors
status: planned
---

# Compile Rust crates on Gust workers

## Problem

`gust cargo` relies on sccache. It cannot use enrolled Sortie sessions. [Dependency information alone does not list everything a crate reads](../reports/rust-inputs.md).

## Design

Cargo stays in charge of the build order. Gust handles individual `rustc` calls through the existing wrapper.

1. **Eligibility.** Library crates with a known set of options. Build scripts, procedural macros, binaries that need the system linker and incremental builds stay local.
2. **Inputs.** Take the crate's sources, every `--extern` file, native libraries and the variables Cargo sets. Run a dependency-only pass to find modules, `include!` files and variables read with `env!`.
3. **Guard against unknown inputs.** A procedural macro can read any file. Cache a crate that uses one only when its declared inputs are complete. Otherwise compile it locally.
4. **Compiler identity.** Hash `rustc`, its libraries and the target's standard library. The worker needs the same toolchain, installed from an official archive with a pinned checksum.
5. **Outputs.** Return `.rlib`, `.rmeta`, dependency files and the JSON messages. Send `.rmeta` first so Cargo can start dependent crates early.

## Checks

A workspace with several crates, features, a build script, a procedural macro and native libraries. Compare a clean build, a full cache hit, an edit deep in the dependency tree, a changed feature, a changed environment variable, a compiler error and a lost worker. Binaries must behave the same as those from plain Cargo.

## Order

After [C and C++](cpp-workers.md), because it reuses that work for compiler identity and path mapping.
