---
kind: report
topic: toolchain fingerprint cost
audience: contributors
date: 2026-12-30
---

# Comparing Go and Zig toolchain fingerprints

**Keep toolchain fingerprinting in the Go coordinator.** A portable Zig helper saved only 0.23 ms/warm lookup (after process launch) while costing +421 ms on full rehashes (narrowed to +5.93 ms with SHA+AVX2, which portable builds cannot assume). Unlike the [compiler shim](shim.md), fingerprinting runs once per build.

## Results

Linux x86-64 workstation, Go 1.27.5 (`GOAMD64=v1`), Zig 0.17.1 (`-Osafe`, `x86_64-linux-musl`), 1,154 files (225,942,955 B), 120 warm / 24 full samples (ms, P50 / nearest-rank P95):

| Build | Warm P50 / P95 | Warm + launch P50 | Full P50 / P95 | Full + launch P50 | Full MiB/s |
| --- | ---: | ---: | ---: | ---: | ---: |
| Go default | 2.973 / 3.360 | 3.993 | 125.689 / 130.189 | 126.945 | 1,714 |
| Go (SHA+AVX2 masked) | 3.278 / 3.647 | 4.300 | 643.389 / 670.295 | 644.575 | 335 |
| Zig baseline | 2.310 / 2.614 | 2.742 | 546.599 / 572.369 | 547.133 | 394 |
| Zig SHA+AVX2 | 2.031 / 2.324 | 2.461 | 130.901 / 137.821 | 131.619 | 1,646 |

Two repeat runs on distro Go 1.27.5 confirmed ordering: portable Zig saved 0.21–0.40 ms warm but lost 417–430 ms on rehashes (warm OS page cache).

## Reproduce

[scripts/toolbench/main.go](../../scripts/toolbench/main.go) rotates [fingerprint.go](../../internal/zig/fingerprint.go) vs [fingerprint.zig](../../scripts/toolbench/fingerprint.zig) under identical walk order, exclusions, metadata, 128 KiB buffer, and atomic publish, verifying identical keys/digests and warm shortcut behavior (`-json` dumps ns):

```sh
GOTOOLCHAIN=go1.27.5 GOAMD64=v1 scripts/headless.sh go run ./scripts/toolbench -walk 120 -hash 24
GUST_TEST_ZIG=zig scripts/headless.sh go test -race -count=1 ./scripts/toolbench
```
