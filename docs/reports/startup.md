---
kind: report
topic: remembering Zig's startup answers
audience: contributors
date: 2026-12-31
---

# Startup without asking Zig again

**Memoizing Linux discovery + parallelizing toolchain walks cut warm build graphs by 42% and warm single objects by 53% vs 0.6.0** (faster in 80/80 pairs each; paired savings 6.6 ms graph, 4.4 ms object; before parallel walks: 5.0 / 3.0 ms):

| Warm build | 0.6.0 med / p95 | New med / p95 |
| --- | ---: | ---: |
| 4-executable graph | 15.51 / 17.20 ms | **8.93 / 9.63 ms** |
| 1 object | 8.41 / 9.16 ms | **3.94 / 4.34 ms** |

Previously: `zig env` + CPU query = 5.2 ms, runner lookup = 4.9 ms, toolchain walk = 2.6 ms. The walk still runs every build across up to 8 threads (1,153 library files in 1.3 ms; deterministic hash order preserves [keys](../../internal/zig/fingerprint_test.go)).

## Method & limits

[compare-builds.py](../../scripts/compare-builds.py) alternated 80 warm pairs on Ryzen 9 7950X, Zig 0.17.1, `/tmp` tmpfs ([disk builds](outputs.md) differ more):

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py path/to/before path/to/after --samples 80
```

Applies on Linux to native `zig` with adjacent lib dir; first build after any keyed change re-queries Zig ([hot-path.md](../designs/hot-path.md#2-remember-compiler-discovery), [startup_test.go](../../internal/zig/startup_test.go)).
