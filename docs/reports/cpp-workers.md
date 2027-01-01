---
kind: report
topic: C and C++ on workers
audience: users, contributors, operators
date: 2026-12-31
---

# gRPC, OpenCV and LLVM on eight workers

**Gust compiled three large CMake projects on eight small virtual machines without a compiler of their own. Every object compared with a local build was the same, byte for byte.** Links, archives and precompiled headers stayed on the client.

## CMake projects

Each project was configured and built with `gust cmake` and Ninja's default job count, with `GUST_ROUTE=remote` and an empty client cache.

| Project | Time | Compiled by workers | Compiled locally | Client CPU time | Objects compared |
| --- | ---: | ---: | --- | ---: | --- |
| gRPC 1.86.1 with its dependencies | 293 s | 2,936 | None | 352 s | 200 of 200 the same |
| OpenCV 5.1.0, four modules | 167 s | 942 | 6 precompiled headers | 109 s | 196 of 196 the same |
| LLVM 23.1.8 with Clang and LLD | 852 s | 3,084 | 537, fixed since | 6,083 s | 200 of 200 the same |

The 537 local LLVM files came from a rule that is [now fixed](#problems-these-projects-found). A second build with the fix and the first build's store took 3,084 results from the store and compiled those 537 on workers, with none left for the client. LLVM's time and CPU time are from the first build and include the local files. No complete LLVM build with the fix and an empty store was timed.

The client CPU time covers everything: finding inputs, code generation, the few local compilations, archives and links. The objects were drawn at random from the compile commands, compiled again on the client with the same command and compared in full. gRPC also has 123 and OpenCV 8 assembler files. CMake has no launcher for those, so they are not in the table. OpenCV has 27 files for NASM, which also stay local.

The projects cover per-file instruction sets up to AVX-512, sources that use a precompiled header, generated headers and files that include hundreds of headers.

## Zig compiler bootstrap probe

The first flagship probe configured the unmodified [Zig source at `c621b773a4`](https://codeberg.org/ziglang/zig/src/commit/c621b773a424d84e0b0d42c7a6500481fe6fc311) through `gust cmake` with CMake's Ninja generator, GCC 16.2.1 and LLVM 23.1.7. It used a local Sortie stand-in with three worker slots and one local slot.

The trace records worker builds for `zig_llvm-ar.cpp` and `wasi.c`. Both objects matched direct GCC compiles byte for byte. Several other C++ objects stayed local because the LLVM SDK header `MCTargetOptions.h` tripped the scanner's assembler-include check. Generated `zig2.c` also stayed local under the opaque-input rule. CMake invokes the stage-three `zig2 build` step by absolute path. The C/C++ wrapper does not intercept that Zig build step.

Stage two linked during the seven-minute probe. The first run and the five-minute resume both reached their time limits during the local stage-three compile. The probe yielded no installed compiler or bootstrap speed comparison.

A follow-up used two four-core Sortie VMs with the same launcher. A fresh-cache CMake replay sent both sample objects to an actual VM. The two objects still matched the direct GCC references byte for byte. The separate live Zig fleet check used both VMs, compiled all four initial programs remotely, replayed four client hits on the warm run, and rebuilt only the edited program on a worker. Native tests, AArch64 objects, session reuse and the isolated local-retry check passed. These results establish live routing and object parity for the sampled actions. Full flagship acceptance remains open.

The live Zig fixture also compared one and four streams on a single four-core VM. Each run compiled four cold actions remotely and verified the executables. Elapsed times were 17.489 s and 12.097 s respectively. This is one fixture pair, with no timing threshold or flagship speedup claim.

Configure and build a disposable checkout of that revision with the stock CMake bootstrap, an installed LLVM/Clang/LLD 23 toolchain and enrolled Gust workers. Use a fixed install prefix for the plain and Gust runs. For an initial object comparison, replay the final compile command printed by `ninja -t commands OBJECT` from the build directory with the original compiler and temporary object and dependency output paths, then compare SHA-256. A flagship pass still requires full artifact checks, edited-input verification and live worker traces.

## Arch Linux packages

Two packages from the official recipes were built with `makepkg` and then with `gust makepkg`, in the same directory and with a fixed `SOURCE_DATE_EPOCH`. The configuration used `-march=native`, `-O3`, link-time optimization and `_FORTIFY_SOURCE`.

| Package | Compiled by workers | Package contents | Messages on stderr | Time | Client CPU time |
| --- | ---: | --- | --- | ---: | ---: |
| OpenEXR 3.5.5, CMake and Make | 334 | All 417 entries the same | The same | 95 instead of 100 s | 211 instead of 518 s |
| libvpx 1.17.0, configure and Make | 359 | All 41 entries the same | The same | 127 instead of 54 s | 182 instead of 173 s |

libvpx got slower and saved nothing. Its files are small, and it runs the compiler a second time for each dependency file. Those 300 calls stay local.

The libvpx times come from a first pair of builds that started in different directories. `.BUILDINFO` and `.MTREE` record the directory and differed. The comparison in the table is from a second pair in one directory, where 294 objects came from the store and 65 from workers.

## Problems these projects found

- **An optional ccache switched Gust off.** gRPC, OpenCV and LLVM all mention compiler launchers for ccache. Gust now steps aside only for a launcher stored in CMake's cache.
- **A mention of `__DATE__` or `__TIME__` kept 537 LLVM files local**, although none of them used it. Gust now asks GCC whether the macro is expanded.
- **A definition of `__has_include` for old compilers** looked like a query for an unknown header.
- **CMake inside a package build lost the route to the workers.**

## Setup

The client was an AMD Ryzen 9 9950X with 30 available hardware threads. It also ran unrelated work, with a load average between 20 and 60. The workers were Sortie virtual machines with 4 CPUs each, reached over the internet. The compiler was GCC 16.2.1. Workers had received it before the gRPC build. Each build ran once.

## Limits

This report does not claim that a build gets faster. There was no undisturbed local build to compare with, and a client with this many CPUs may well be faster alone. The gain measured here is the client's CPU time. A smaller client gains more. The first use of a worker takes another 20 to 70 seconds per compiler, because it receives about 28 MB for each of C and C++.
