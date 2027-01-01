---
kind: research
topic: Cosmopolitan toolchain compilation and caching
audience: contributors
date: 2026-12-31
---

# How Cosmopolitan compiles Actually Portable Executables

## Sources

Read and tested 2026-12-31: [Cosmopolitan repo](https://github.com/jart/cosmopolitan) (`Makefile`, `build/{config,definitions,rules}.mk`), [cosmocc README](https://github.com/jart/cosmopolitan/blob/master/tool/cosmocc/README.md), [cosmocc](https://github.com/jart/cosmopolitan/blob/master/tool/cosmocc/bin/cosmocc) and [cosmocross](https://github.com/jart/cosmopolitan/blob/master/tool/cosmocc/bin/cosmocross) scripts, and local Linux x86-64 tests against `https://cosmo.zip/pub/cosmocc/cosmocc.zip` (GCC 16.2.0 / Clang 23).

## Findings

| Finding | Source | Implication for Gust |
| --- | --- | --- |
| 4 fat drivers (`cosmocc`, `cosmoc++`, `unknown-unknown-cosmo-{cc,c++}`) + 4 single-arch drivers (`{x86_64,aarch64}-unknown-cosmo-{cc,c++}`) | `tool/cosmocc/bin`, local | Recognize all 8 directly and inside Make/Ninja/CMake |
| Fat `-c -o dir/foo.o` writes `dir/foo.o` (x86_64, `tlscc`+`fixupobj`) AND `dir/.aarch64/foo.o` (aarch64, `fixupobj`); `-MD`/`-MMD` writes both depfiles | `cosmocc` L494–560, local | Store/restore both arch objects and depfiles together |
| `ccache` restores only `foo.o`, breaking link (`linker input missing concomitant .aarch64/...`) | Local `ccache` test | Never auto-route Cosmopolitan via `ccache`/`distcc`/`sccache`; use Gust's cache |
| `cosmocc -E`/`-M`/`-MM` undefines `__x86_64__`, `__k8__`, `__linux__`, hiding arch-guarded headers | `cosmocc` L457–492, local | Probe x86_64 and aarch64 backends separately with actual flags |
| Reads `MODE` (`dbg`/`tiny`/`sysv`/`optlinux`/`tinylinux`), `COSMOS` (`cosmocross` `-isystem $COSMOS/include`), `-m*`, `-Xx86_64*`/`-Xaarch64*` | `cosmocc`/`cosmocross`, local | Include `MODE`, `COSMOS`, and mode/arch flags in keys and probes |
| `cosmocc --version` prints hardcoded `GCC_VERSION=16.2.0` | `cosmocc` L10–25 | Fingerprint driver, `tlscc`, `fixupobj`, `mktemper`, `cc1`/`cc1plus`/`as`/`clang` |
| `foo.o` and `.aarch64/foo.o` are byte-deterministic across runs (C, C++, `-mclang`) | Local `cmp` | Safe byte-for-byte caching |
| Rejects args with spaces, `.s`/`.S`, `-S`, `-march=native`, PCH | `cosmocc` L135–335 | Pass through to preserve exact diagnostics/exit codes |
| Linux `binfmt_misc` may hand `MZ` APEs to Wine unless `/usr/bin/ape` or `assimilate` is used | `README.md`, local | Run APE tests via `ape` or inspect objects without triggering Wine |

## Not verified

- macOS/BSD host `cosmocc` execution (Linux x86-64 tested only).
- Remote Sortie worker distribution for `cosmocc`.
