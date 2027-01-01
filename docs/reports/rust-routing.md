---
kind: report
topic: routing for Cargo builds
audience: users, contributors, operators
date: 2026-12-31
---

# When workers make a Cargo build faster

**Default Cargo builds with workers match plain Cargo; with `-j 32`, a 4-CPU client built 32 release crates in 24.2–27.0 s vs 32.0 s once workers held `rustc`.**

## Results

32 independent release crates + 1 binary, 4-CPU client (`taskset` on Ryzen 9 7950X), four 4-CPU Sortie VMs, `rustc` 1.100.1, cold caches:

| Command | Workers | Time | Remote |
| --- | --- | ---: | ---: |
| `cargo build` | None | 32.0 s, 32.0 s | — |
| `gust cargo build` | Enrolled | 32.6 s | 0 |
| `cargo build -j 32` | None | 38.9 s | — |
| `gust cargo build -j 32` | 2/4 cold (missing libs) | 42.6 s | 18 |
| `gust cargo build -j 32` | Ready | **24.2 s, 27.0 s** | 22 |

`GUST_ROUTE=remote` was worst (16 crates timed out >60 s vs 16.1 s plain, compounded by a [worker lock left by a killed client](../designs/large-fleets.md); a separate 8-worker all-remote test took 1,394 s vs 727 s plain on 4 CPUs).

## Conclusions & limits

- Local-first routing prevents idle client CPUs; default `-j` stays on `sccache`.
- Workers receive jobs only after toolchain upload (~24 MB Rust libs took ~18 s on first job).
- Idle clients wait 1 min before overtaking remote jobs (immediate takeover discarded nearly finished remote work).
- Independent crates favor distribution; deep chains gain less. At measurement time Cargo opened fresh 4–11 s sessions each build (before [kept sessions](sessions.md) extended to Cargo). Only 1–2 runs per cell.
