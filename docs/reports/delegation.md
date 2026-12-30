---
kind: report
topic: Make and Cargo compiler delegation
audience: users, contributors
date: 2026-12-31
---

# What the shared compiler shim costs

**Make saved about 5 ms per 32 warm cache hits.** The new route beat Gust 0.3.0 in 61 of 72 paired runs. **Cargo had no consistent winner** for a single warm library. The new route won 34 of 72 pairs and the median difference changed sign between runs. Configuring the cache directly gave the lowest median in every workload.

Gust 0.3.0 used shell scripts for Make and selected sccache directly for Cargo. Commit `cd5ba36` uses the same embedded Zig shim for both. For Cargo, an explicit [`RUSTC_WRAPPER=sccache`](../cookbook/traditional.md#cargo-and-rustc) still selects the direct wrapper. The direct comparison below runs the build tool with its cache configured and no Gust process.

## Measurements

Each time cell shows **median / p95 in milliseconds** for 36 runs. The paired difference is the median of the new time minus the 0.3.0 time within each round. A negative value means the new route was faster. The last column counts those rounds. Each workload links to its raw measurements.

| Workload | Direct | Gust 0.3.0 | Gust cd5ba36 | Paired ms | Faster |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Make, first run](delegate-installed.jsonl) | 76.06 / 88.21 | 83.43 / 101.78 | 77.75 / 97.05 | -5.09 | 29/36 |
| [Make, repeat](delegate-installed-repeat.jsonl) | 71.19 / 77.67 | 79.36 / 87.46 | 76.10 / 80.49 | -4.81 | 32/36 |
| [Cargo, first run](delegate-installed.jsonl) | 64.46 / 70.22 | 66.69 / 70.47 | 67.14 / 73.45 | +1.09 | 15/36 |
| [Cargo, repeat](delegate-installed-repeat.jsonl) | 64.31 / 71.19 | 67.06 / 78.54 | 67.39 / 77.77 | -0.33 | 19/36 |
| [Make, recording only](delegate-recording.jsonl) | 8.30 / 9.17 | 15.71 / 16.76 | 11.46 / 12.38 | -4.21 | 36/36 |
| [Rust, recording only](delegate-recording.jsonl) | 31.00 / 33.44 | 32.09 / 34.47 | 35.08 / 38.28 | +3.06 | 3/36 |

The [benchmark](../../scripts/delegatebench/) ran on one Linux x86-64 workstation with 32 logical CPUs. Each round tried all three routes. Each six-round cycle used all six orders, with consecutive pairs in reverse order. The timer covered process launch through exit, including Gust and the build driver. Cache setup, output removal and checks ran outside the timer. The p95 uses nearest rank.

- **Make** ran `make -B -j4` for 16 C and 16 C++ objects. Direct Make used ccache in `CC` and `CXX`. Each Gust run used ordinary compiler names.
- **Cargo** built a dependency-free library offline with `CARGO_INCREMENTAL=0`. The driver removed the entire target directory before each build. The direct control set `RUSTC_WRAPPER` to sccache.
- **Recording only** replaced both caches with argument recorders. Real Make dispatched 32 actions and a simulated Cargo driver issued 32 serial wrapper calls. Every argument had to match. The extra Rust dispatch cost about 3 ms across those calls. These rows exclude compilation and cache work.

Each installed run started with empty private caches and a dedicated sccache Unix socket. The direct warm-up had to miss on every action. Both Gust warm-ups had to hit and trace the expected route, including native shim evidence for the new build. The driver checked cache counter changes and matched every output against the direct build by SHA-256. Across both installed runs it verified 6,912 C and C++ hits and 216 Rust hits.

The toolchain was GNU Make 4.4.1, GCC and G++ 16.2.1, ccache 4.14.1, Cargo and rustc 1.100.1 and sccache 0.19.0. Both Gust executables used Go 1.27.5. The candidate's CLI and library sources matched `cd5ba36`. Its embedded shim matched an independent Zig 0.17.1 build byte for byte. These local warm measurements cover the complete routes, including other launcher changes between revisions. They cannot predict cold compilation, larger projects or distributed build times.

## Impact on Zig

The [paired Zig measurements](zig-delegation.json) compare 0.3.0 with the same source revision as the new route, using Zig 0.17.1. Across 80 warm pairs the median for four executables went from 16.585 to 16.442 ms. One object went from 10.541 to 10.625 ms. The new binary was faster in 39 and 44 pairs respectively. Neither comparison shows a consistent change. Every pair produced matching output hashes and action keys.

## Reproduce

From the repository root, check all 648 archived samples and the table offline. The replay only reads the saved timings and counters.

```sh
scripts/headless.sh go test ./scripts/delegatebench
for data in docs/reports/delegate-*.jsonl
do
    scripts/headless.sh go run ./scripts/delegatebench --analyze "$data"
done
```

To collect fresh data, use the installed compilers and caches above. Put the released 0.3.0 executable at `bin/gust-v0.3.0` and a separate [native build](../cookbook/traditional.md#verify-the-integration) at `bin/gust`. Each command creates its own fixture and cache. Keep the two installed runs separate so a change in machine load remains visible.

```sh
mkdir -p .scratch
results=$(mktemp -d .scratch/delegation.XXXXXXXX)
scripts/headless.sh go build -o "$results/delegatebench" ./scripts/delegatebench
for block in installed installed-repeat
do
    scripts/headless.sh "$results/delegatebench" --installed --require-zig --rounds 36 \
        --baseline bin/gust-v0.3.0 --candidate bin/gust --out "$results/$block.jsonl"
done
scripts/headless.sh "$results/delegatebench" --require-zig --rounds 36 \
    --baseline bin/gust-v0.3.0 --candidate bin/gust --out "$results/recording.jsonl"
```
