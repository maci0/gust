---
kind: report
topic: Make and Cargo compiler delegation
audience: users, contributors
date: 2026-12-31
---

# What the shared compiler shim costs

**Make saved ~5 ms per 32 warm hits** (beating Gust 0.3.0 in 61/72 paired runs). **Cargo showed no consistent difference** for one warm library (34/72 pairs won; sign flipped between blocks). Direct wrapper configuration remained fastest in all workloads.

Commit `cd5ba36` replaces 0.3.0's Make shell scripts and direct Cargo `sccache` launch with the shared embedded Zig shim (`RUSTC_WRAPPER=sccache` still bypasses it; see [traditional.md](../cookbook/traditional.md#cargo-and-rustc)).

## Measurements

Median / nearest-rank p95 (ms, 36 rounds); paired delta = `cd5ba36 - 0.3.0` (negative = faster):

| Workload | Direct | Gust 0.3.0 | Gust `cd5ba36` | Paired ms | Faster |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Make, first run](delegate-installed.jsonl) | 76.06 / 88.21 | 83.43 / 101.78 | 77.75 / 97.05 | -5.09 | 29/36 |
| [Make, repeat](delegate-installed-repeat.jsonl) | 71.19 / 77.67 | 79.36 / 87.46 | 76.10 / 80.49 | -4.81 | 32/36 |
| [Cargo, first run](delegate-installed.jsonl) | 64.46 / 70.22 | 66.69 / 70.47 | 67.14 / 73.45 | +1.09 | 15/36 |
| [Cargo, repeat](delegate-installed-repeat.jsonl) | 64.31 / 71.19 | 67.06 / 78.54 | 67.39 / 77.77 | -0.33 | 19/36 |
| [Make, recording only](delegate-recording.jsonl) | 8.30 / 9.17 | 15.71 / 16.76 | 11.46 / 12.38 | -4.21 | 36/36 |
| [Rust, recording only](delegate-recording.jsonl) | 31.00 / 33.44 | 32.09 / 34.47 | 35.08 / 38.28 | +3.06 | 3/36 |

[scripts/delegatebench/](../../scripts/delegatebench/) ran on a 32-thread Linux x86-64 workstation (GNU Make 4.4.1, GCC/G++ 16.2.1, `ccache` 4.14.1, Cargo/`rustc` 1.100.1, `sccache` 0.19.0, Go 1.27.5, Zig 0.17.1 shim), cycling all 6 route permutations per 6 rounds:
- **Make:** `make -B -j4` (16 C + 16 C++ objects; direct used `ccache` in `CC`/`CXX`).
- **Cargo:** offline dependency-free library (`CARGO_INCREMENTAL=0`, clean `target/` each run).
- **Recording only:** 32 arg-recording invocations (Make real; Rust simulated serial), showing ~3 ms extra Rust dispatch overhead without cache/compile time.

Verified 6,912 C/C++ hits and 216 Rust hits against direct SHA-256 outputs. Local warm measurements do not predict cold, large, or distributed builds.

## Impact on Zig

[zig-delegation.json](zig-delegation.json) (80 warm pairs, Zig 0.17.1): 4 executables 16.585→16.442 ms (39/80 faster); 1 object 10.541→10.625 ms (44/80 faster)—no consistent shift, identical keys/hashes.

## Compile-only dispatch with native linker selection

On 2027-01-01, `delegatebench` compared `GUST_LINKER=default` and `auto` with the same Go 1.27.5 binary and embedded Zig 0.17.1 shim on Linux x86-64. Both ran through identical shell launchers setting only that variable. Make recorded 32 compiler argument lists per sample at three jobs. The `-c` calls went straight to the cache recorder. The fixture checked all arguments and the candidate's Zig trace.

| Route | Median ms | p95 ms |
| --- | ---: | ---: |
| Direct recorder | 24.035 | 37.288 |
| Default | 34.417 | 61.225 |
| Auto | 33.068 | 98.264 |

Auto finished first in 13 of 24 pairs. The median paired difference was −0.379 ms and the tail was slower. The 1.04× ratio of medians falls far short of 10,000×. This dispatch check measures neither actual link time nor a 99% resource saving. Run the existing benchmark with `--only make --require-zig --rounds 24 --jobs 3 --units 32` and the two launchers as baseline and candidate.

## Reproduce

Analyze archived 648 samples offline:

```sh
scripts/headless.sh go test ./scripts/delegatebench
for data in docs/reports/delegate-*.jsonl; do scripts/headless.sh go run ./scripts/delegatebench --analyze "$data"; done
```

Collect fresh data with `bin/gust-v0.3.0` and a [native build](../cookbook/traditional.md#verify-the-integration) at `bin/gust`:

```sh
mkdir -p .scratch
results=$(mktemp -d .scratch/delegation.XXXXXXXX)
scripts/headless.sh go build -o "$results/delegatebench" ./scripts/delegatebench
for block in installed installed-repeat; do
    scripts/headless.sh "$results/delegatebench" --installed --require-zig --rounds 36 \
        --baseline bin/gust-v0.3.0 --candidate bin/gust --out "$results/$block.jsonl"
done
scripts/headless.sh "$results/delegatebench" --require-zig --rounds 36 \
    --baseline bin/gust-v0.3.0 --candidate bin/gust --out "$results/recording.jsonl"
```
