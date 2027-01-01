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

Same setup as [rust-routing.md](rust-routing.md) (32 independent crates + 1 binary, 4-CPU client, four 4-CPU Sortie VMs with pre-cached `rustc`, single run each). Local library caching skips proc-macro consumers and incremental builds ([rust-workers.md](../designs/rust-workers.md#results-from-the-client)). The [current local route](../cookbook/traditional.md#cargo-and-rustc) can work without sccache or worker enrollment.

## Cargo workspace on four Sortie workers

On 2027-01-01 all 18 actions matched plain Cargo on the [generated workspace](../cookbook/verification.md#cargo-workspace). This small graph was **103× slower** with forced remote placement than plain Cargo. The clean replay avoided every compiler job and still took **3.15× as long** as that phase's plain build. These measurements test placement and correctness. They support keeping local slots first.

| Clean release phase | Plain ms | Gust ms | Hits | Remote | Local | Active workers |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| New client cache | 283 | 29,276 | 0 | 18 | 0 | 4 |
| Replay | 403 | 1,271 | 18 | 0 | 0 | 0 |
| Edit all 16 leaves | 286 | 20,671 | 1 | 17 | 0 | 4 |
| Edit procedural macro | 564 | 10,875 | 16 | 2 | 0 | 1 |
| Broken leaf | 137 | 926 | 6 | 0 | 1 | 0 |
| Repair during simulated outage | 494 | 1,383 | 16 | 0 | 2 | 0 |

Every successful build matched file names, SHA-256 and executable bits for library archives, metadata, dependency files, macro shared objects and the final program. The program printed the expected value each time. The broken leaf produced the same rendered compiler diagnostic and Cargo status 101. Cargo can cancel siblings in different orders. The outage used a failing offline provider.

| Phase | Client CPU ms plain / Gust | Peak KiB plain / Gust | Setup sent bytes raw / wire | Action wire bytes sent / received |
| --- | ---: | ---: | ---: | ---: |
| New client cache | 624 / 2,506 | 186,128 / 87,876 | 0 / 19,292 | 19,943,457 / 245,392 |
| Replay | 596 / 1,411 | 160,936 / 86,804 | 0 / 0 | 0 / 0 |
| Leaf edits | 603 / 2,043 | 185,592 / 87,868 | 0 / 19,292 | 17,675,361 / 47,234 |
| Macro edit | 820 / 1,611 | 155,064 / 80,928 | 5,254,735 / 2,463,594 | 9,088 / 837 |
| Broken leaf | 174 / 856 | 107,488 / 84,132 | 0 / 0 | 0 / 0 |
| Outage | 730 / 1,578 | 153,560 / 136,652 | 0 / 0 | 0 / 0 |

One sample per phase, Linux x86-64 Ryzen 9 7950X client, Rust and Cargo 1.100.1, Gust with [per-stream standard libraries](../architecture/build.md#direct-rust-actions), `-j 4`, two local slots and two scan slots, one stream per machine. No sessions retained. The workers already held the runtime and the first selected sysroot files. The macro edit needed additional standard files. Worker CPU and memory, connection bootstrap and inbound setup traffic are outside these counters. Peak RSS is the largest single client process. The first run spent 31,148 ms connecting across four overlapping streams and only 814 ms compiling remotely.

The 10,000× speed and 99% resource goals remain unmet. A fresh compilation still runs rustc. A cache hit still discovers inputs, verifies them and restores outputs.
