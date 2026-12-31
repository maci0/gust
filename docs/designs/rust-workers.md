---
kind: design
topic: native Rust workers
audience: contributors
status: in progress
---

# Compile Rust crates on Gust workers

## Goal

Compile Cargo jobs on enrolled Sortie workers with the compiler selected on the client. Preserve Cargo's graph, compiler output, and project settings.

## Current behavior

The native route supports eligible Linux x86-64 library compilations and consumers of compatible, locally linked proc macros. Cargo runs locally. Without workers, Gust uses its existing wrapper selection. Explicit compiler wrappers take precedence.

## Design

1. **Eligibility.** Start with native library jobs. Remove Cargo's profile-provided incremental directory for worker actions. An explicit `CARGO_INCREMENTAL=1` keeps those jobs local.
2. **Inputs.** Use a dep-info scan with binary dependency reporting. Hash the reachable externs, declared regular files inside the package or `OUT_DIR`, native archives and Cargo-provided compile-time values. For system native search directories, include named static archives and any that shadow a staged archive. Keep scans and local fallback compiles under independent limits. Exclude Cargo registry configuration, credentials and build-only process settings.
3. **Proc macro consumers.** Stage locally linked macro libraries, package files, the workspace manifest and Cargo-provided values. Macro calls to `std::env::var` and reads outside the package can escape rustc's dependency report. Private inherited values and external files are absent in the worker sandbox. A macro that supplies a default for either can produce different output without a compiler error. Keep affected packages local with `GUST_RUST_LOCAL_PACKAGES`. Comparing expanded tokens under both environments is a possible additional check, with extra compiler work.
4. **Compiler identity.** Fingerprint the client's `rustc`, runtime and native sysroot. Workers reuse the verified runtime by digest and receive the sysroot files each action needs.
5. **Outputs.** Restore verified `.rlib`, `.rmeta` and dep-info before replaying rustc's JSON artifact messages. The first route returns the complete action. Delivering verified metadata earlier could improve Cargo pipelining.

## Settings

Direct Cargo builds with enrolled workers check the client cache first, then offer eligible misses to a worker. This leaves local compiler slots available for unsupported work and retries. An explicit `GUST_ROUTE` takes precedence. With `auto`, free local slots get initial work and overflowing jobs go to workers. Rust does not start a second compiler for the same action.

[Configuration](../contracts/configuration.md) describes the separate scan and local compiler limits and package overrides.

## Failure handling

The wrapper executes the original compiler when eligibility, verification or a worker fails. It preserves the local result and diagnostics. A changed source, extern or toolchain input discards an in-flight worker result before publication.

## Implementation steps

1. Verify library artifacts and cache invalidation with the client's compiler, Cargo inputs and native archives.
2. Verify proc-macro consumers, independent scan capacity and interruption.
3. Verify the client linker's driver, startup files, native libraries and arguments for remote linking.
4. Compare complete workspace outputs and measure both cold and runtime-warm builds.

## Checks

Compare artifact bytes with an ordinary Cargo build using the same effective compiler options and paths. Exercise replay, source and dependency edits, generated and environment inputs, uninterpretable options, compiler errors, worker loss and interruption. A successful build alone does not establish distribution. Real build measurements must include actual worker events and local reasons.

## Measurement

Record cache state, runtime setup, transfer bytes, connection and queue time, dependency scans, compilation time and total build wall time. Compare a small multi-crate project and a large workspace. Report a local final link separately when it dominates the critical path.

## Out of scope

Remote linking and compiling proc-macro producers are outside the initial library implementation. Execution of build scripts and built programs stays local.
