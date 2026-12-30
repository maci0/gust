---
kind: design
topic: native Rust workers
audience: contributors
status: planned
---

# Compile Rust crates on Gust workers

## Goal

`gust cargo build` should compile independent crates on the enrolled Sortie machines and reuse them locally, without a separate cache service.

## Current behavior

Cargo calls the [shim](../architecture/build.md#one-shim-for-several-compilers) for each crate, and the shim passes the call to an installed sccache. sccache cannot use the enrolled sessions. Without sccache, Gust adds nothing to a Cargo build.

[Dependency information alone does not list everything a crate reads](../reports/rust-inputs.md), so it is not a sufficient cache key.

## Design

Cargo stays in charge of features, build order, build scripts and linking. Gust handles single `rustc` calls.

### Eligible calls

Accept a call that builds one library crate of type `lib` or `rlib` and requests only link output, metadata and dependency information. Every option must be known.

These stay on the existing route:

- build scripts and the programs they run
- procedural macro crates, because the client's compiler must load them
- binaries, tests, dynamic libraries and static libraries, because they use the system linker
- incremental builds, unless the user turns incremental compilation off
- crates with `-C linker-plugin-lto`, profile data, compiler plugins or an unresolved `target-cpu=native`
- unstable `-Z` options

### Inputs

| Input | How it is found |
| --- | --- |
| Source files, `include!`, `include_str!`, `include_bytes!` | Dependency information from the compiler |
| Files that would change module lookup | Both `name.rs` and `name/mod.rs`, including the missing one |
| Other crates | Every `--extern` and matching files in `-L dependency=` directories |
| Native libraries | `-l` and `-L native=` |
| Environment | Variables listed as `env-dep` in dependency information, plus all `CARGO_*` variables and `OUT_DIR` |
| Generated files | Files below `OUT_DIR` that the crate reads |
| Options | All arguments, with output paths normalized |

The dependency list is known only after a compilation. The first build of a crate therefore records it, and later builds use the recorded list to calculate the full key. A changed listed file leads to a new compilation, which records a new list.

### Procedural macros

A procedural macro can read any file and any variable without telling the compiler. A crate that uses one is eligible only when the macro crate is on a reviewed list of macros known to depend on their input alone, such as `serde_derive`. The key includes the macro's own compiled library. All other crates with macros compile locally.

A worker must load the same macro library, so those jobs need the same operating system and architecture as the client.

### Compiler identity

Hash `rustc`, the libraries in its `lib` directory and the standard library of the target. The version text alone is not enough, because distributions modify the compiler.

### Compiler on the worker

Install the official toolchain with the matching version from Rust's distribution server. Verify it against a pinned SHA-256, as the [Zig installation](../../internal/worker/toolchain.go) does. Then compare fingerprints. A compiler from a Linux distribution will not match, so those clients use the local cache only.

### Outputs

Return `.rlib`, `.rmeta`, the dependency file and the JSON messages. Cargo starts dependent crates as soon as it sees the metadata message, so the worker sends `.rmeta` first. The shim passes that message on once the file is in place.

Remap source paths so panics and debug information contain the client's paths.

## Settings

| Setting | Effect |
| --- | --- |
| `GUST_RUST=auto` | Use the native route for eligible crates, then sccache |
| `GUST_RUST=wrappers` | Use only sccache, as today |

The first release keeps `wrappers` as the default. An explicit `RUSTC_WRAPPER` always wins. The trace gives the reason for each ineligible crate.

## Failure handling

| Event | Result |
| --- | --- |
| The worker is lost before metadata arrives | The crate returns to the [scheduler](scheduling.md) |
| The worker is lost after metadata was passed on | Compile locally. The new metadata must be identical, otherwise the build fails with a clear message instead of mixing two versions |
| Compiler error | Run the original command locally and show its messages |
| An input changes during the job | Discard the result and run the original command |
| Unknown option or macro | Local compilation, with the reason in the trace |

## Implementation steps

1. Reuse compiler identity, path mapping and routing from the [C and C++ work](cpp-workers.md).
2. Parse `rustc` arguments and dependency information, with tests.
3. Record keys without using them. Compare repeated builds and look for unstable inputs.
4. Add the local cache behind `GUST_RUST=auto`.
5. Install toolchains on workers and run library crates there.
6. Send metadata early.
7. Add the reviewed macro list.
8. Compare with sccache on real workspaces, then decide on the default.

## Checks

- A workspace with ten crates, features, a build script, generated code, a procedural macro, a native library and a binary.
- A clean build, a full hit, an edit in the lowest crate, a changed feature, a changed `env!` variable, a changed build script output and a new `mod.rs`.
- A compiler error and a warning, with identical JSON messages.
- `cargo test`, `cargo check`, `cargo clippy` and `cargo doc` still work. Calls that are not eligible pass through.
- A lost worker before and after the metadata message.
- Programs give the same output as those built by plain Cargo. Libraries have the same symbols.
- The [Rust compass example](../cookbook/traditional.md#try-the-rust-example) works on both routes.

## Measurement

Build two public workspaces of different sizes with plain Cargo, sccache and Gust. Cover a clean build, a full hit and an edit in a low-level crate. Report time, client CPU, transferred bytes and the share of eligible crates.

## Out of scope

Remote linking, remote build scripts and a shared cache for several users.

## Open questions

- What share of a typical dependency tree uses procedural macros? If it is large, the reviewed list decides how useful this feature is.
- Is metadata identical between two compilations of the same crate on different machines? Step 5 has to prove it before metadata is sent early.
