---
kind: research
topic: Cosmopolitan toolchain compilation and caching
audience: contributors
date: 2026-12-31
---

# How Cosmopolitan compiles Actually Portable Executables

## Sources

- [Cosmopolitan repository](https://github.com/jart/cosmopolitan) (`Makefile`, `build/config.mk`, `build/definitions.mk`, `build/rules.mk`), read 2026-12-31.
- [Cosmopolitan toolchain guide](https://github.com/jart/cosmopolitan/blob/master/tool/cosmocc/README.md), read in full 2026-12-31.
- [Fat driver script `cosmocc`](https://github.com/jart/cosmopolitan/blob/master/tool/cosmocc/bin/cosmocc) and [single-architecture driver script `cosmocross`](https://github.com/jart/cosmopolitan/blob/master/tool/cosmocc/bin/cosmocross), read in full 2026-12-31.
- Local tests against the published `cosmocc` release archive (`https://cosmo.zip/pub/cosmocc/cosmocc.zip`, GCC 16.2.0 / Clang 23) on Linux x86-64, run 2026-12-31.

## Findings

| Finding | Source | What follows for Gust |
| --- | --- | --- |
| The toolchain provides four fat drivers (`cosmocc`, `cosmoc++`, `unknown-unknown-cosmo-cc`, `unknown-unknown-cosmo-c++`) and four single-architecture drivers (`x86_64-unknown-cosmo-cc`, `x86_64-unknown-cosmo-c++`, `aarch64-unknown-cosmo-cc`, `aarch64-unknown-cosmo-c++`). | `tool/cosmocc/bin`, confirmed locally | Gust must recognize all eight names directly and inside `make`, `ninja` and `cmake`. |
| A fat compile (`cosmocc -c -o dir/foo.o foo.c`) writes **both** `dir/foo.o` (x86_64) and `dir/.aarch64/foo.o` (aarch64), running `tlscc` on x86_64 and `fixupobj` on both objects. With `-MD` or `-MMD`, it also writes two dependency files (`<dep>` and `<dir>/.aarch64/<dep>`, defaulting to `<out>.d` when `-o` is given). | `cosmocc` lines 494–560, confirmed locally | Every fat cache entry must store and restore both architecture objects and any generated dependency files together. |
| Wrapping `cosmocc` with `ccache` breaks linking on cache hits: `ccache` only restores `foo.o`, omits `.aarch64/foo.o`, and `cosmocc` then fails with `linker input missing concomitant .aarch64/...`. | Confirmed locally with installed `ccache` | Gust must never route Cosmopolitan drivers through `ccache`, `distcc` or `sccache` automatically; it must handle them with its own verified cache. |
| `cosmocc -E`, `-M` and `-MM` invoke x86_64 GCC with `__x86_64__`, `__k8__`, `__linux__` and similar macros undefined. Architecture-guarded headers (`#ifdef __x86_64__` / `#ifdef __aarch64__`) are omitted from `cosmocc -M`. | `cosmocc` lines 457–492, confirmed locally | Dependency discovery for fat compiles must probe both the x86_64 and aarch64 legs separately with their actual underlying compilers and flags. |
| Both `cosmocc` and `cosmocross` read `MODE` (`dbg`, `tiny`, `sysv`, `optlinux`, `tinylinux`) and mode flags (`-mdbg`, `-mtiny`, `-msysv`, `-moptlinux`, `-mtinylinux`, `-mcosmo`, `-mclang`, `-mgcc`, `-Xx86_64...`, `-Xaarch64...`). `cosmocross` also reads `COSMOS` to prepend `-isystem $COSMOS/include`. | `cosmocc` and `cosmocross`, confirmed locally | Action keys and dependency probes must include `MODE`, `COSMOS` and all Cosmopolitan mode and architecture-prefixed flags. |
| `cosmocc --version` prints a hardcoded string (`GCC_VERSION=16.2.0`) and ignores changes to toolchain binaries. | `cosmocc` lines 10–25 | Toolchain identity must fingerprint the driver script, helper binaries (`tlscc`, `fixupobj`, `mktemper`) and underlying compiler binaries (`cc1`, `cc1plus`, `as`, `clang`). |
| `cosmocc` objects (`foo.o` and `.aarch64/foo.o`) are byte-for-byte deterministic across repeated runs for C, C++ and `-mclang`. | Confirmed locally with `cmp` | Cached outputs can be compared and restored byte-for-byte. |
| `cosmocc` rejects arguments containing spaces, assembly inputs (`.s`/`.S`), `-S`, `-march=native` and precompiled headers. | `cosmocc` lines 135–335 | Gust passes unsupported invocations directly to the real driver so its exact diagnostics and exit status are preserved. |
| On Linux hosts whose `binfmt_misc` sends `MZ` headers to Wine, APE executables need `/usr/bin/ape` registered or `assimilate` to run natively without Wine. | `tool/cosmocc/README.md`, confirmed locally | Headless verification must never trigger Wine; it should run APE test outputs via `ape` when present or inspect object files directly. |

## Not verified

- macOS and BSD host execution of `cosmocc` (tested on Linux x86-64 only; path and script handling follow POSIX `sh` and `filepath` conventions).
- Remote distribution of Cosmopolitan compilations on Sortie workers (left for future work after local verified caching is proven).
