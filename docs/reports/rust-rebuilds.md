---
kind: report
topic: repeated Cargo builds
audience: users, contributors
date: 2026-12-31
---

# Cargo builds in a row

**Cleanly rebuilding 32 crates took 0.8 s vs [32 s plain Cargo](rust-routing.md)** once Gust began caching locally compiled libraries and reusing open sessions across Cargo builds:

| `gust cargo build --release -j 32` | Wall | Hits | Remote | Local | Max connect |
| --- | ---: | ---: | ---: | ---: | ---: |
| First build | 25.5 s | 0 | 19 | 14 | 7.0 s |
| New sources, open sessions | 23.4 s | 0 | 28 | 5 | 0.9 s |
| Same sources, deleted `target/` | **0.8 s** | 32 | 0 | 1 | None |

Only the final binary linked locally on build 3; open sessions shifted 28 vs 19 crates to workers.

## Setup & limits

Same setup as [rust-routing.md](rust-routing.md) (32 independent crates + 1 binary, 4-CPU client, four 4-CPU Sortie VMs with pre-cached `rustc`, single run each). Local library caching skips proc-macro consumers and incremental builds ([rust-workers.md](../designs/rust-workers.md#results-from-the-client)); without `-j` > CPUs, Cargo uses `sccache`.
