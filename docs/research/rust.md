---
kind: research
topic: Rust compilation caching
audience: contributors
date: 2026-12-31
---

# Caching and distributing Rust compilations

Sources read 2026-12-31: [sccache Rust docs](https://github.com/mozilla/sccache/blob/main/docs/Rust.md) & `src/compiler/rust.rs`, [Cargo source](https://github.com/rust-lang/cargo), [rustc book](https://doc.rust-lang.org/rustc/).

| Finding | Implication for Gust |
| --- | --- |
| `rustc` emits staticlibs without system linker (`sccache` caches them) | Staticlibs are eligible |
| `sccache` excludes `CARGO_MAKEFLAGS`, `CARGO_TARGET_DIR`, `CARGO_BUILD_*`, `CARGO_REGISTRIES_*` | Exclude too (**registry vars hold tokens—never send to workers**) |
| Dep-info distinguishes unset vs empty env vars | Preserve distinction in key |
| Proc-macro dependency tracking APIs are unstable | Stable macros can read unreported files |
| `sccache` runs `rustc` dep-info scan before every compile | Enables cold-machine hits |
| Cargo unblocks dependents on `.rmeta` artifact message | Prioritize `.rmeta` delivery |
| `--remap-path-prefix` breaks on paths containing `=` | Mark ineligible |
| Generated files may embed absolute paths | Mirror exact client paths on workers |
| Without a jobserver, `rustc` uses all host CPUs | Worker must supply concurrency control |
| Distro `rustc` uses `/usr/lib` | Hash only `rustc`, its loaded libs, and `rustlib` |
| Cargo honors `RUSTC_WRAPPER`, `CARGO_BUILD_RUSTC_WRAPPER`, `build.rustc-wrapper` | Respect all three |
| Official manifests share the download server | Pin checksums in Gust |

**Upcoming Cargo changes:** 1.103 (est. March 2027) stops embedding metadata in libs by default (must support flag); 1.100 changed build-dir layout (test both); 1.99+ disables incremental under `CI`. Cargo has no built-in replacement cache.

## Not verified

Cross-host `.rmeta` byte identity (needs test in [rust-workers.md](../designs/rust-workers.md)); share of crates using proc macros.

## Cargo jobs and sysroot selection

Checked 2027-01-01.

- [Cargo's environment](https://doc.rust-lang.org/cargo/reference/environment-variables.html) distinguishes an unset wrapper from an empty override. Workspace wrappers can change artifact names. Preserve both settings, including empty values.
- [Cargo build](https://doc.rust-lang.org/cargo/commands/cargo-build.html#miscellaneous-options) accepts positive, negative and default job counts. Cargo owns parallelism even when the client's CPUs cover every job. A cache lookup requires no idle worker.
- [The rustc book](https://doc.rust-lang.org/rustc/command-line-arguments.html#--sysroot-override-the-system-root) describes sysroot crate lookup and `--extern` candidates. A Linux x86-64 rustc 1.100.1 binary dependency scan of a library returning a constant selected 107 MiB of metadata from a 378 MiB target library directory. Uploading the whole directory would include unrelated compiler and sanitizer artifacts.
- [The worker](../../internal/worker/slots.go) locks missing digests in order. [The stream](../../internal/worker/wire.go) allows one missing-input request per exchange. A cold runtime and the selected standard files can share one request, with per-file verification and no changes to the Cargo action key.

## Concurrent link memory

Checked 2027-01-01.

- [Cargo profile LTO](https://doc.rust-lang.org/cargo/reference/profiles.html#lto) can request full graph ThinLTO even when codegen uses one unit. Inspect the actual `-C lto=thin` and `--emit` arguments because dependencies and compiler probes can use different modes.
- [Linux procfs](https://www.kernel.org/doc/html/latest/filesystems/proc.html) exposes proportional set size (PSS) in `smaps_rollup`. It apportions shared resident pages between users. Summed RSS counts shared pages repeatedly. The per-thread `children` file lists only direct children and can miss processes exiting during enumeration. A periodic process-tree sample gives a lower-bound observation of sustained memory use, with no guarantee of finding a short peak.
