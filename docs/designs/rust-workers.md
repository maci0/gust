---
kind: design
topic: native Rust workers
audience: contributors
status: in progress
---

# Compile Rust crates on Gust workers

## Problem

Distribution must preserve Cargo's graph and use the compiler selected on the client's machine. [Ordinary dependency information does not list everything a crate reads](../reports/rust-inputs.md).

## Design

Cargo stays in charge of the build order. Gust handles individual `rustc` calls through the existing wrapper.

1. **Eligibility.** Start with native library jobs. A worker action drops Cargo's profile-provided incremental directory. An explicit `CARGO_INCREMENTAL=1` keeps the job local.
2. **Inputs.** Run a dep-info scan with binary dependency reporting. Hash the reachable externs, including metadata files where rustc selected them, declared source and generated files, native archives and Cargo-provided compile-time values. A shared limit covers local scans and fallback compilation.
3. **Proc macro consumers.** Stage locally linked macro shared objects, the package files, the workspace manifest and Cargo-provided values. The compiler runs at its original paths in a mount namespace. Macro calls to `std::env::var` and reads of files outside the package can escape rustc's dependency report. Private inherited variables and external files are absent in the worker sandbox. A macro that supplies a default for either can produce different output without a compiler error. Add its consumer to `GUST_RUST_LOCAL_PACKAGES` to keep the full local environment and filesystem behavior. Compare complete library output sets to direct builds on a real workspace. Comparing expanded tokens under both environments is a possible additional check, with extra compiler work for macros.
4. **Compiler identity.** Fingerprint the client's `rustc`, its runtime and native sysroot. Workers reuse the verified runtime by digest and receive the sysroot files each action needs.
5. **Outputs.** Return verified `.rlib`, `.rmeta` and dep-info, then replay rustc's JSON artifact messages. The first route resumes Cargo once the action is complete.

## Checks

A workspace with several crates, features, a build script, a procedural macro and native libraries. Compare a clean build, a full cache hit, an edit deep in the dependency tree, a changed feature, a changed environment variable, a compiler error and a lost worker. Binaries must behave the same as those from plain Cargo.

## Order

Library jobs and proc macro consumers use the portable compiler first. Linking binaries and building proc macros remotely follow once the worker can verify the native linker, startup files and library closure. Build scripts continue to execute on the client.
