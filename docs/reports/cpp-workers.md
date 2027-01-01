---
kind: report
topic: C and C++ on workers
audience: users, contributors, operators
date: 2026-12-31
---

# gRPC, OpenCV and LLVM on eight workers

**Gust compiled gRPC, OpenCV, and LLVM on eight 4-CPU VMs with no installed compiler; 596/596 sampled objects matched local GCC byte-for-byte.** Links, archives, and PCH creation stayed local.

## CMake projects

Built via `gust cmake` + Ninja default `-j`, `GUST_ROUTE=remote`, empty client cache:

| Project | Wall | Remote | Local | Client CPU | Sampled parity |
| --- | ---: | ---: | ---: | ---: | --- |
| gRPC 1.86.1 + deps | 293 s | 2,936 | 0 | 352 s | 200/200 |
| OpenCV 5.1.0 (4 modules) | 167 s | 942 | 6 PCH | 109 s | 196/196 |
| LLVM 23.1.8 (Clang+LLD) | 852 s | 3,084 | 537 (fixed since) | 6,083 s | 200/200 |

After fixing the `__DATE__`/`__TIME__` rule below, a warm-store LLVM rebuild hit 3,084 units and compiled all 537 remotely with 0 local (no clean LLVM timing rerun). Client CPU includes dependency scans, codegen, local compiles, archives, and links; excluded from table: 123 gRPC + 8 OpenCV CMake asm files (no CMake launcher) and 27 OpenCV NASM files. Covers per-file ISAs up to AVX-512, PCH consumers, generated headers, and deep include graphs.

## Arch Linux packages

Built with `makepkg` vs `gust makepkg` in the same dir with fixed `SOURCE_DATE_EPOCH` (`-march=native`, `-O3`, LTO, `_FORTIFY_SOURCE`):

| Package | Remote | Package parity | Stderr | Wall | Client CPU |
| --- | ---: | --- | --- | ---: | ---: |
| OpenEXR 3.5.5 (CMake/Make) | 334 | 417/417 entries | Identical | 95 vs 100 s | 211 vs 518 s |
| libvpx 1.17.0 (configure/Make) | 359 | 41/41 entries | Identical | 127 vs 54 s | 182 vs 173 s |

`libvpx` regressed because tiny TUs plus 300 extra local dep-gen compiler calls outweighed offload (timings from initial two-dir pair; parity from single-dir pair with 294 hits + 65 remote).

## Problems these projects found

- Optional `ccache` lines disabled Gust → now defers only to cached CMake launchers.
- Unexpanded `__DATE__`/`__TIME__` mentions kept 537 LLVM files local → now checks actual GCC expansion.
- Legacy `__has_include` fallback definitions looked like unknown header queries.
- CMake inside `makepkg` lost the worker route.

## Setup & limits

Client: Ryzen 9 9950X (30 threads, load 20–60 from unrelated work). Workers: eight 4-CPU Sortie VMs over internet, GCC 16.2.1 pre-uploaded (cold upload ~28 MB each for C and C++, +20–70 s/compiler). Single runs without an idle local baseline—evidence proves byte parity and client CPU savings, not wall-time speedup on a 30-thread client.
