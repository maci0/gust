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

The native route supports eligible Linux x86-64 library compilations, compatible proc macros and their consumers, and executables and build scripts with supported native links. Cargo runs locally. Without workers, Gust uses its existing wrapper selection. Explicit compiler wrappers take precedence.

## Design

1. **Eligibility.** Accept native library jobs and links using a supported GNU driver with a system linker or Rust's bundled LLD. Remove Cargo's profile-provided incremental directory for worker actions. An explicit `CARGO_INCREMENTAL=1` keeps those jobs local.
2. **Inputs.** Use a dep-info scan with binary dependency reporting. Hash the reachable externs, declared regular files inside the package, its Cargo workspace root or `OUT_DIR`, native archives and Cargo-provided compile-time values. For system native search directories, include named static archives and any that shadow a staged archive. Keep scans and local fallback compiles under independent limits. Exclude Cargo registry configuration, credentials and build-only process settings.
3. **Proc macro consumers.** Stage compatible macro libraries, package files, the workspace manifest and Cargo-provided values. Macro calls to `std::env::var` and reads outside the package can escape rustc's dependency report. Private inherited values and external files are absent in the worker sandbox. A macro that supplies a default for either can produce different output without a compiler error. Keep affected packages local with `GUST_RUST_LOCAL_PACKAGES`. Comparing expanded tokens under both environments is a possible additional check, with extra compiler work.
4. **Compiler identity.** Fingerprint the client's `rustc`, runtime, native sysroot and bundled linker tools. Workers reuse the verified runtime by digest and receive the sysroot and linker files each action needs.
5. **Outputs.** Restore verified `.rlib`, `.rmeta`, dep-info and executables before replaying rustc's JSON artifact messages. This route returns the complete action. Delivering verified metadata earlier could improve Cargo pipelining.

### Results from the client

A library that the client compiled is stored as well, under the same key as a worker's result. The wrapper keeps rustc's messages, and the coordinator checks the dependency file, the inputs and the outputs with the code that checks a worker's result.

This leaves out compilations that could read files nobody reports:

- crates that run a procedural macro
- links, where the linker chooses the libraries
- incremental compilations, which Cargo uses for the workspace's own crates in debug builds

## Settings

Direct Cargo builds check the client cache first and then use the same [scheduler](scheduling.md) as Zig, with `auto` as the default. Free local slots get the first jobs, and the overflow goes to workers. This keeps a build from becoming slower than plain Cargo. See the [measurements](../reports/rust-routing.md).

An idle client takes over a job once a worker has held it for a minute. Unlike Zig, the two cannot race. Cargo's own process becomes the local compiler and writes its outputs in place, so the worker's result can no longer be used once it has started. Taking over at once threw away work that was seconds from finishing.

Cargo's default job count equals the CPU count, so nothing overflows without a higher `-j`. In that case Gust skips this route and uses installed sccache as it does without workers. Raising the job count automatically would also change `NUM_JOBS` for build scripts and the number of compiler threads. Gust leaves that choice to the user.

The scheduler treats a worker as one machine. For Sortie, a Cargo build can open up to four sessions to a machine when every existing session is busy. Each session carries logical job streams. The build shares these sessions across compiler toolchains and leaves healthy ones [open for the next build](sessions.md), which can be a Zig build. The keeper holds one session per machine, and a relay holds all of them. With a gateway, the sessions still share one SSH relay. Each worker process uses the same store, including its upload and weighted compile locks.

[Configuration](../contracts/configuration.md) describes the separate scan and local compiler limits and package overrides.

## Failure handling

The wrapper executes the original compiler when eligibility, verification or a worker fails. It preserves the local result and diagnostics. A changed source, extern or toolchain input discards an in-flight worker result before publication.

## Implementation steps

1. Verify library artifacts and cache invalidation with the client's compiler, Cargo inputs and native archives.
2. Verify proc-macro consumers, independent scan capacity and interruption.
3. For supported Linux x86-64 links, preserve the client's driver and linker. Discover the native closure with the client's linker and Cargo build-script directives, hash the driver, runtime, startup files and libraries, and stage them at their original paths. Limit simultaneous LTO jobs to account for memory pressure.
4. Compare complete workspace outputs and measure both cold and runtime-warm builds.

## Checks

Compare artifact bytes with an ordinary Cargo build using the same effective compiler options and paths. Exercise replay, source and dependency edits, generated and environment inputs, uninterpretable options, compiler errors, worker loss and interruption. A successful build alone does not establish distribution. Real build measurements must include actual worker events and local reasons.

## Measurement

Record cache state, runtime setup, transfer bytes, connection and queue time, dependency scans, compilation time and total build wall time. Compare a small multi-crate project and a large workspace. Report a local final link separately when it dominates the critical path.

## Out of scope

Execution of build scripts and built programs stays local.
