---
kind: research
topic: Rust compilation caching
audience: contributors
date: 2026-12-31
---

# Caching and distributing Rust compilations

Sources were read on 2026-12-31. Main sources are [sccache's Rust support](https://github.com/mozilla/sccache/blob/main/docs/Rust.md) and its `src/compiler/rust.rs`, the [Cargo source](https://github.com/rust-lang/cargo), and the [rustc book](https://doc.rust-lang.org/rustc/).

| Finding | What follows for Gust |
| --- | --- |
| sccache also caches static libraries, because rustc creates them without the system linker | Static libraries can be eligible |
| sccache leaves some Cargo variables out of its key, including `CARGO_MAKEFLAGS`, `CARGO_TARGET_DIR`, `CARGO_BUILD_*` and `CARGO_REGISTRIES_*` | Do the same. **Registry variables can contain tokens and must never reach a worker** |
| Dependency information distinguishes an unset variable from an empty one | Keep that difference in the key |
| The functions that let a procedural macro declare its inputs are still unstable | On stable Rust, a macro can read files that nobody reports |
| sccache runs rustc once for dependency information before each compilation | A fresh machine can then hit immediately. A recorded list cannot do that |
| Cargo starts dependent crates when it receives a message for an `.rmeta` file | Sending metadata first is worthwhile |
| `--remap-path-prefix` cannot handle a client path that contains `=` | Such calls are not eligible |
| sccache refuses some remote jobs that read generated files, because those can contain absolute paths | Use the client's exact paths on the worker |
| Without a job server, each rustc uses as many threads as there are CPUs | The worker has to provide one |
| A distribution's rustc has `/usr/lib` as its library directory | Hash only rustc, the libraries it loads and `rustlib` |
| Cargo reads a wrapper from `RUSTC_WRAPPER`, `CARGO_BUILD_RUSTC_WRAPPER` and `build.rustc-wrapper` | Respect all three |
| Official toolchain manifests list archive checksums, but come from the same server as the archives | Keep pinned checksums in Gust |

## Coming changes

- Cargo's documentation says version 1.103, planned for March 2027, will stop embedding metadata in libraries by default. Gust must accept that option, or nearly every crate becomes ineligible.
- Cargo 1.100 changed the build directory layout. Path rules need tests with older and newer versions.
- Incremental compilation is off when `CI` is set, since Cargo 1.99.

Cargo has no built-in compilation cache that replaces this work.

## Not verified

- Identical metadata from two machines. The [design](../designs/rust-workers.md) needs a test for this.
- The share of crates that use procedural macros.
