---
kind: report
topic: toolchain fingerprint cost
audience: contributors
date: 2026-12-30
---

# Comparing Go and Zig toolchain fingerprints

**Keep this check in the Go coordinator.** A portable Zig helper saved 0.23 ms per warm lookup after paying for its own process. When the compiler or library changed, a full rehash through that helper cost 421 ms more than the existing Go call. On this CPU, enabling SHA and AVX2 for Zig shrank that gap to 5.93 ms. A portable release cannot assume every worker supports both features.

Gust pays for the toolchain check once per coordinator launch. The [compiler shim](shim.md) can start many times per build. Moving this one check to a separate process has a different payoff.

## Results

One Linux x86-64 workstation, Go 1.27.5 and Zig 0.17.1. Each variant used 120 warm and 24 full samples. Both implementations covered the same 1,154 files, including the compiler, totaling 225,942,955 bytes. All computed the same SHA-256 fingerprint.

The warm path recomputes the metadata key and reads the matching saved fingerprint. All times are milliseconds. P50 is the median and P95 is the nearest-rank 95th percentile.

| Build | Warm P50 | Warm P95 | Including launch P50 |
| --- | ---: | ---: | ---: |
| Go default | 2.973 | 3.360 | 3.993 |
| Go with SHA and AVX2 masked | 3.278 | 3.647 | 4.300 |
| Zig baseline | 2.310 | 2.614 | 2.742 |
| Zig with SHA and AVX2 | 2.031 | 2.324 | 2.461 |

A full rehash adds the second filesystem walk, reading and hashing all eligible bytes, and replacing the saved fingerprint. Throughput uses the full file byte count divided by the inner median.

| Build | Full P50 | Full P95 | Including launch P50 | MiB/s |
| --- | ---: | ---: | ---: | ---: |
| Go default | 125.689 | 130.189 | 126.945 | 1,714 |
| Go with SHA and AVX2 masked | 643.389 | 670.295 | 644.575 | 335 |
| Zig baseline | 546.599 | 572.369 | 547.133 | 394 |
| Zig with SHA and AVX2 | 130.901 | 137.821 | 131.619 | 1,646 |

The coordinator already runs Go. Its incremental cost is the Go inner time. A separate Zig executable incurs the full wall time. Two repeat runs with the host's distribution build of Go 1.27.5 gave the same ordering. Portable Zig saved 0.21–0.40 ms on a warm lookup but took 417–430 ms longer on a rehash. The results apply to this filesystem, compiler distribution and host CPU.

## How to reproduce

Run from the Gust root on Linux x86-64 with Zig 0.17.1 on PATH and Go 1.27.5 installed. The comparison uses only the two standard libraries. Temporary variants and their isolated fingerprint cache live under `.scratch/toolbench`.

```sh
GOTOOLCHAIN=go1.27.5 GOAMD64=v1 scripts/headless.sh go run ./scripts/toolbench -walk 120 -hash 24
```

For raw timings in nanoseconds, add `-json`. To check the exclusion rule and failure cases on a tiny local fixture, run the parity tests.

```sh
GUST_TEST_ZIG=zig scripts/headless.sh go test -race -count=1 ./scripts/toolbench
```

The [driver](../../scripts/toolbench/main.go) calls the [production Go function](../../internal/zig/fingerprint.go) or the [Zig counterpart](../../scripts/toolbench/fingerprint.zig) in separate processes. Each round rotates which build goes first. The inner timer starts with known compiler and library paths and includes the sorted filesystem walk. The outer wall timer also charges for process startup, output and exit. Compiler discovery, building the probes and the driver's output checks happen outside these timings.

Every trial must produce the same metadata key and the same content fingerprint. Before it times anything, the driver removes the saved fingerprint, requires a complete recomputation and temporarily substitutes a known value to prove that every implementation takes the shortcut on a hit. All variants use the same file order, top-level exclusions, metadata fields, 128 KiB read buffer and atomic publication. Full rehash runs remove the fingerprint between samples and reuse the OS page cache. They measure recomputation on cached files. A cold disk could change the result.

The Go default builds for `GOAMD64=v1` with runtime CPU dispatch. The masked diagnostic turns off SHA and AVX2 for that executable. The two Zig builds use `-Osafe` and target `x86_64-linux-musl`. The driver skips the `baseline+sha+avx2` build unless every CPU listed by the host advertises both instructions. The masked and baseline cases help separate CPU feature selection from the choice of language.
