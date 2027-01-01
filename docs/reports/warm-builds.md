---
kind: report
topic: cached builds compared with Zig alone
audience: users, contributors
date: 2026-12-31
---

# Cached builds, with and without Gust

**Gust 0.7.0 beats plain Zig's cache in all three unchanged workloads** (previously 4 small binaries took 23.6 ms vs 13.8 ms in [shim.md](shim.md)):

| Cached build | Zig alone | With Gust | Runs |
| --- | ---: | ---: | ---: |
| 4 small executables (`-j4`) | 13.4 ms (p95 15.3) | **8.5 ms** (p95 9.2) | 24 |
| 64 objects (`-j4`) | 96.4 ms (p95 102.4) | **26.9 ms** (p95 28.7) | 24 |
| 4 executables + `build.zig` after clean | 748 ms | **59 ms** | 8 |

A clean copy in a second checkout took 61 ms with Gust vs 765 ms plain (1 run; first cold Gust run took 563 ms before `build.zig` cached).

## Setup, limits & reproduce

32-thread Ryzen 9 7950X, Zig 0.17.1, no workers, `/tmp` tmpfs, rotated order on [examples/zig](../../examples/zig). Unchanged builds only; cold builds match plain Zig, and ineligible inputs ([cli.md](../contracts/cli.md#eligibility)) use Zig's own cache. First two rows reproduce via `make shimbench`.
