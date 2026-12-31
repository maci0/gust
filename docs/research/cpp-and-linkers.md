---
kind: research
topic: C and C++ caching, distribution and linkers
audience: contributors
date: 2026-12-31
---

# C and C++ caching, distribution and linkers

Sources were read on 2026-12-31. **Tested** marks a small local experiment with GCC 16.2.1, Clang 23.1.7 or rustc 1.100.1.

## Finding what a compilation reads

On 2026-12-31 the [GCC preprocessor option reference](https://gcc.gnu.org/onlinedocs/gcc/Preprocessor-Options.html) confirmed that `-MD` writes dependency output without implying `-E`. The first worker milestone runs the original GCC dependency options in the sandbox so the generator gets GCC's exact target quoting and dependency ordering. The [CMake launcher property](https://cmake.org/cmake/help/latest/prop_tgt/LANG_COMPILER_LAUNCHER.html) confirms that Ninja and Makefile generators pass the compiler and its arguments to the stored launcher.

| Finding | Source | What follows for Gust |
| --- | --- | --- |
| `gcc -M` omits a file that is only tested with `__has_include`. Clang lists it | Tested, [Clang source](https://github.com/llvm/llvm-project/blob/main/clang/lib/Frontend/DependencyFile.cpp) | Compiler output alone is not a complete key with GCC |
| A header created later, earlier in the search path, can make a cached result stale. sccache documents this as a limit. ccache says it cannot detect every case | [sccache](https://github.com/mozilla/sccache/blob/main/docs/Local.md), [ccache](https://ccache.dev/manual/latest.html) | Record the places where a header was **not** found |
| GCC looks for `header.gch` in each directory before the header. It can use a stale one while `-M` lists only the header | Tested, [GCC manual](https://gcc.gnu.org/onlinedocs/gcc/Precompiled-Headers.html) | Record missing `.gch` files too |
| `-M` combined with `-o`, `-MD` or `-MF` overwrites the object or writes the wrong file | Tested | Remove output options before asking for dependencies |
| Both compilers list `#embed` files in dependency output | Tested | `#embed` can be supported from the start |
| ccache does not cache a source or header that changed at or after its own start | [ccache](https://ccache.dev/manual/latest.html) | Apply the same rule. A check after the job is not enough |
| Environment variables such as `CPATH`, `C_INCLUDE_PATH`, `GCC_EXEC_PREFIX`, `COMPILER_PATH` and `SOURCE_DATE_EPOCH` change results | [GCC manual](https://gcc.gnu.org/onlinedocs/gcc/Environment-Variables.html) | Add them to the key, or do not cache |

## Identifying and shipping a compiler

- `-print-prog-name` returns a bare name for some programs, so it needs a `PATH` lookup. **Tested**
- The compilers load large shared libraries, such as `libLLVM` or `libisl`. These affect results and belong in the identity. **Tested**
- Clang reads [configuration files](https://clang.llvm.org/docs/UsersManual.html) automatically.
- [icecream](https://github.com/icecc/icecream) and [sccache-dist](https://github.com/mozilla/sccache/blob/main/docs/Distributed.md) package the compiler with its libraries and run it in an isolated root.

## Paths in results

`-ffile-prefix-map` covers debug information and `__FILE__` in [GCC](https://gcc.gnu.org/onlinedocs/gcc/Overall-Options.html) and [Clang](https://clang.llvm.org/docs/ClangCommandLineReference.html). **Warnings and errors still show the real path.** Tested. One C file gave identical objects from two directories with this option at `-g -O2`. C++ was not tested.

## Other systems

| System | Approach | Lesson |
| --- | --- | --- |
| [distcc pump mode](https://github.com/distcc/distcc/blob/master/man/distcc.1) | Analyzes includes itself and assumes identical system headers | Avoid. Its manual warns of wrong results without warning |
| icecream | Ships a compiler archive and uses a chroot | Copy the idea |
| sccache-dist | Preprocesses locally and ships the toolchain | [Preprocessed text can change results](../reports/cpp-preprocessing.md) |
| [recc](https://gitlab.com/BuildGrid/buildbox/buildbox) | Uses compiler dependencies or `clang-scan-deps`, and can also cache links | Closest to Gust's design |
| [reclient](https://github.com/bazelbuild/reclient) | Uses `clang-scan-deps` or a faster custom scanner | Dependency scanning can become the bottleneck |

## Linkers

| Linker | Version | Linux architectures | License |
| --- | --- | --- | --- |
| [mold](https://github.com/rui314/mold) | 3.1.0, 2026-12-24 | x86, ARM, RISC-V, PowerPC, s390x, LoongArch and more | MIT |
| LLD | 23.1.8, 2026-12-15 | x86, ARM, RISC-V, PowerPC, LoongArch and more | Apache-2.0 with LLVM exceptions |
| [Wild](https://github.com/wild-linker/wild) | 0.11.0, 2026-10-24 | x86-64, ARM64, RISC-V, LoongArch, early PowerPC | Apache-2.0 or MIT |
| GNU ld | 2.47, 2026-07-26 | All | GPL |

[gold is deprecated](https://lists.gnu.org/archive/html/info-gnu/2025-02/msg00001.html). Do not support it.

### Selecting one

| Linker | GCC accepts it from | Program GCC runs | Program Clang runs |
| --- | --- | --- | --- |
| LLD | 9 | `ld.lld` | `ld.lld` |
| mold | [12](https://github.com/gcc-mirror/gcc/blob/releases/gcc-12/gcc/common.opt) | `ld.mold` | `ld.mold` |
| Wild | [16](https://github.com/gcc-mirror/gcc/blob/releases/gcc-16/gcc/common.opt) | `wild` | `ld.wild`, so use `--ld-path=wild` |

### Rust

- rustc has used [LLD by default](https://blog.rust-lang.org/2025/09/01/rust-lld-on-1.90.0-stable/) on x86-64 Linux since version 1.90. It passes `-fuse-ld=lld` itself.
- Cargo's [fingerprint](https://github.com/rust-lang/cargo/blob/HEAD/src/compiler/fingerprint/mod.rs) includes `RUSTFLAGS` and the configured linker, so changing either rebuilds every crate.
- rustc [reads the linker's error text](https://github.com/rust-lang/rust/blob/main/compiler/rustc_codegen_ssa/src/back/link.rs) to decide whether to retry, and uses a response file only when the command is too long.
- Since version 1.97, linker output appears as a compiler warning by default.

### Published speed

mold's README reports linking Clang 21 with debug information in 1.34 seconds, against 3.71 for Wild and 6.19 for LLD, on a 64-core Threadripper. These are the project's own figures. On an M1 Ultra it reports Wild ahead of mold. Gust needs its own measurement.

mold and Wild use at most 32 threads. `MOLD_JOBS=1` limits mold to one link at a time to save memory.

## Not verified

- How well `zig cc` supports `-M` and prefix mapping compared with Clang.
- That GNU ld does most of its work on one core. No primary statement was found.
- Any run of mold or Wild. Neither is installed on the test machine.
