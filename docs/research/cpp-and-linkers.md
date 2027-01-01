---
kind: research
topic: C and C++ caching, distribution and linkers
audience: contributors
date: 2026-12-31
---

# C and C++ caching, distribution and linkers

Read 2026-12-31. **Tested** = local experiment with GCC 16.2.1, Clang 23.1.7, or `rustc` 1.100.1.

## Finding what a compilation reads

[GCC preprocessor docs](https://gcc.gnu.org/onlinedocs/gcc/Preprocessor-Options.html) confirm `-MD` does not imply `-E` (worker milestone 1 runs GCC dep flags in sandbox for exact quoting/order); [CMake launcher docs](https://cmake.org/cmake/help/latest/prop_tgt/LANG_COMPILER_LAUNCHER.html) confirm Ninja/Make pass compiler + args to the launcher.

| Finding | Source | Implication |
| --- | --- | --- |
| `gcc -M` omits `__has_include`-only files (Clang includes them) | Tested, [Clang](https://github.com/llvm/llvm-project/blob/main/clang/lib/Frontend/DependencyFile.cpp) | `-M` alone is incomplete for GCC |
| New headers earlier in search path can poison caches (`sccache`/`ccache` caveat) | [sccache](https://github.com/mozilla/sccache/blob/main/docs/Local.md), [ccache](https://ccache.dev/manual/latest.html) | Record negative search paths |
| GCC prefers sibling `header.gch` without listing it in `-M` | Tested, [GCC PCH](https://gcc.gnu.org/onlinedocs/gcc/Precompiled-Headers.html) | Record missing `.gch` paths too |
| `-M` with `-o`/`-MD`/`-MF` clobbers outputs | Tested | Strip output flags before scanning |
| Both compilers list `#embed` files in dep output | Tested | Support `#embed` from the start |
| `ccache` skips files modified at/after scan start | [ccache](https://ccache.dev/manual/latest.html) | Enforce same mtime/ctime guard |
| `CPATH`, `C_INCLUDE_PATH`, `GCC_EXEC_PREFIX`, `COMPILER_PATH`, `SOURCE_DATE_EPOCH` affect output | [GCC env](https://gcc.gnu.org/onlinedocs/gcc/Environment-Variables.html) | Key & forward, or exclude |

## Native Node tasks in Turborepo

Checked 2027-01-01 on Linux x86-64 with Node 24.22.3, npm 12.2.3 and [Turborepo 2.11.19](https://registry.npmjs.org/@turbo%2flinux-64/2.11.19). Verified the archive against the registry's SHA-512 integrity field before extracting the CLI. Ran an offline npm workspace under Bubblewrap with network access disabled and [telemetry off](https://turborepo.dev/docs/telemetry).

Turborepo's [strict mode](https://turborepo.dev/docs/crafting-your-repository/using-environment-variables) filters task variables. In a real task a temporary `gcc` on `PATH` still ran. It received neither `GUST_INTERNAL_TRAD_DIR`, `GUST_INTERNAL_CPP_SOCKET` nor `CCACHE_PREFIX`. In loose mode the same task saw all three. A symlink to the [normal dispatcher](../../internal/shim/delegate.zig) would lack the original compiler path under the default policy. Changing the environment policy would expose unrelated variables.

The [run options](https://turborepo.dev/docs/reference/run) separate whole-task caching from compiler invocation. This CLI rejected combining `--force` with `--cache`. Using `--cache=local:w` executed the task regardless of saved results. A compiled [Node-API addon](https://nodejs.org/api/n-api.html) gives a runnable check of both compilation and local linking. JavaScript-only tasks have no native compiler action to distribute.

## Compiler identity, paths & prior art

- `-print-prog-name` may return bare names needing `PATH` lookup; shared libs (`libLLVM`, `libisl`) affect output (**tested**); Clang auto-loads [config files](https://clang.llvm.org/docs/UsersManual.html).
- `-ffile-prefix-map` ([GCC](https://gcc.gnu.org/onlinedocs/gcc/Overall-Options.html), [Clang](https://clang.llvm.org/docs/ClangCommandLineReference.html)) normalizes debug info and `__FILE__` (**tested**: identical `-g -O2` C objects across dirs; C++ untested), but **diagnostics still show real paths**.
- Prior art: avoid [distcc pump](https://github.com/distcc/distcc/blob/master/man/distcc.1) (assumes identical system headers) and [sccache-dist](https://github.com/mozilla/sccache/blob/main/docs/Distributed.md) preprocessing ([counterexamples](../reports/cpp-preprocessing.md)); adopt [icecream](https://github.com/icecc/icecream)'s packaged compiler + isolated root; watch scan cost like [recc](https://gitlab.com/BuildGrid/buildbox/buildbox) / [reclient](https://github.com/bazelbuild/reclient).

## Linkers

| Linker | Version | Linux arches | License | GCC min / prog | Clang prog |
| --- | --- | --- | --- | --- | --- |
| [mold](https://github.com/rui314/mold) | 3.1.0 (2026-12-24) | x86, ARM, RISC-V, PPC, s390x, LoongArch+ | MIT | [12](https://github.com/gcc-mirror/gcc/blob/releases/gcc-12/gcc/common.opt) / `ld.mold` | `ld.mold` |
| LLD | 23.1.8 (2026-12-15) | x86, ARM, RISC-V, PPC, LoongArch+ | Apache-2.0+LLVM | 9 / `ld.lld` | `ld.lld` |
| [Wild](https://github.com/wild-linker/wild) | 0.11.0 (2026-10-24) | x86-64, ARM64, RISC-V, LoongArch, early PPC | Apache-2.0/MIT | [16](https://github.com/gcc-mirror/gcc/blob/releases/gcc-16/gcc/common.opt) / `wild` | `ld.wild` (use `--ld-path=wild`) |
| GNU `ld` | 2.47 (2026-07-26) | All | GPL | Default | Default |

[GNU gold is deprecated](https://lists.gnu.org/archive/html/info-gnu/2025-02/msg00001.html) (do not support).

- **Rust:** [LLD default on x86-64 Linux since 1.90](https://blog.rust-lang.org/2025/09/01/rust-lld-on-1.90.0-stable/) (`-fuse-ld=lld`); [Cargo fingerprints](https://github.com/rust-lang/cargo/blob/HEAD/src/compiler/fingerprint/mod.rs) include `RUSTFLAGS`/linker; [rustc link.rs](https://github.com/rust-lang/rust/blob/main/compiler/rustc_codegen_ssa/src/back/link.rs) parses linker stderr for retries and prints extra output as warnings since 1.97.
- **Published speed:** mold README reports Clang 21 debug link in 1.34 s vs 3.71 s (Wild) and 6.19 s (LLD) on 64-core Threadripper (Wild ahead on M1 Ultra). Both cap at 32 threads (`MOLD_JOBS=1` saves RAM).

### Comparing linked ELF programs

Checked 2027-01-01. [ELF dynamic linking](https://gabi.xinuos.com/elf/08-dynamic.html) defines the ordered dependencies, runtime search path and shared object name. The [ELF symbol table](https://gabi.xinuos.com/elf/05-symtab.html) distinguishes binding, visibility, type and undefined references. Different linkers can place functions at different addresses without changing these properties. Compare named application symbols, dynamic metadata and actual execution. Inspect the stack and RELRO headers and check for build IDs separately.

The local test host provided LLD 23.1.7. Isolated, package-digest-verified copies of mold 3.0.0 and Wild 0.11.0 expose `ld.mold`, `wild` and `ld.wild`. Test the driver-selected linker using its banner. Named executables alone provide insufficient evidence.

## Not verified

- `zig cc` `-M` and prefix-map parity with Clang, and the single-core GNU `ld` claim.

## AArch64 GCC for Kbuild

Checked 2027-01-01. [Kbuild](https://docs.kernel.org/kbuild/kbuild.html#cross-compile) uses `ARCH` for the target architecture and `CROSS_COMPILE` for the tool prefix. Linux 6.19's Makefile invokes `$(CROSS_COMPILE)gcc` for the target and `gcc` for host programs. [GCC's developer options](https://gcc.gnu.org/onlinedocs/gcc/Developer-Options.html) expose the target and subprogram paths. On the x86-64 client, GCC 16.2.0 reports `aarch64-linux-gnu`, resolves the frontend under `/usr/lib/gcc` and uses binutils from `/usr/aarch64-linux-gnu/bin`. The compile-only Make probe produced an AArch64 ELF object before any changes to Gust's worker route.

Review on 2027-01-01 reproduced four [AArch64 CPU option](https://gcc.gnu.org/onlinedocs/gcc/AArch64-Options.html) cases that bypassed the exact `=native` check. The x86-64 hosted cross compiler rejected `-march=native+crypto`, `-mcpu=native+crc` and an assembler `-march=native` locally. The worker planner should leave these diagnostics with that compiler. GCC accepted the versioned `-Wa,-march=armv8.5-a` for AArch64. Compiler and target are separate checks. The [ELF header](https://gabi.xinuos.com/elf/02-eheader.html) identifies the machine even when an interpreter path is present.

The saved kernel audit accepted a native ELF and an empty C inventory with 1,000 assembly records. Repeating the audit without the cross environment skipped C reconciliation. Check the architecture recorded during preparation against the actual reference ELF and require a positive count of Kbuild C compilations.
