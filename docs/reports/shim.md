---
kind: report
topic: compiler shim implementation
audience: contributors
date: 2026-12-30
---

# Does a Zig shim speed up Gust?

The experiment changes just the executable that Zig's build runner starts for each compiler action. The coordinator, caches, worker executable, local socket protocol and outputs are identical. The Go variant invokes Gust itself. The Zig variant invokes a [separate native shim](../../scripts/shimbench/shim.zig) built with runtime safety checks. Both forward the same compiler replies.

## Reproduce

Use Linux x86-64 with Zig 0.17.1 and Go 1.27.5. This builds both clients and the measurement tool, then checks them against a local socket server and warm real build graphs.

```sh
make shimbench
```

Run the same benchmark on each [enrolled Sortie worker](../cookbook/fleet.md#check-enrolled-sortie-workers) after the local build. This sends only the stripped programs and the authored fixtures. Each machine does its own timing so network delay stays outside the samples.

```sh
scripts/headless.sh bin/shimbench --fleet -samples 16 -starts 240
```

Measure the common Go code that runs once per invocation, independently of the choice of shim.

```sh
GUST_TEST_ZIG=zig scripts/headless.sh go test -run '^$' -bench BenchmarkPreflight -benchmem -benchtime=24x ./internal/zig
```

## Local results

The second run used 300 alternating starts per shim and 24 runs of each warm graph per variant. All values are median milliseconds on a 32-thread Linux host. The relay exchanges an 18 KiB response and verifies every byte. Full builds require all planned cache keys to match. The standalone Zig column uses Zig's ordinary warm cache without Gust.

| Workload | Go shim | Zig shim | Standalone Zig |
| --- | ---: | ---: | ---: |
| Start, relay, exit | 1.267 | 0.332 | — |
| 4 executables, four jobs | 75.061 | 73.142 | 13.511 |
| 64 objects, one job | 143.312 | 142.727 | 192.174 |
| 64 objects, four jobs | 111.487 | 108.459 | 97.137 |
| 64 objects, 16 jobs | 112.328 | 112.530 | 57.712 |

An earlier two-way run with 400 starts and 32 builds per variant measured 1.383 and 0.342 ms per relay, 75.576 and 73.559 ms on four executables and 112.558 and 108.959 ms on 64 objects with four jobs. Launching one process faster does not imply that every process startup contributes that full saving to elapsed build time.

The shared Go code spent 51.47 ms per warm toolchain fingerprint, 8.85 ms per target query and 5.85 ms locating Maker over 24 iterations. The fingerprint checked metadata for the compiler and 19,516 library files. Reducing that work without missing changes is the first local optimization to test.

## Distributed correctness

Both variants passed all nine phases on four Sortie workers, including native execution, four tests, AArch64 output inspection, an embedded-file edit, a replay with an empty client cache and a simulated outage. The initial build took 10.43 seconds with Go and 10.61 seconds with Zig. The two runs had different worker cache hit counts, so those numbers establish the scale of the workload only. They do not establish a speed difference between languages.

## Four-core VM results

Each VM also ran the benchmark as a standalone build host. This isolates the cost of starting a shim on a four-core machine. In normal distributed operation only the launcher starts these shims. The workers stay in Go. Each cell shows the Go and Zig medians in milliseconds, in that order. These runs used 240 starts and 16 warm builds per case on each host.

| Host | Shim round trip | 4 executables, four jobs | 64 objects, four jobs | 64 objects, one job |
| --- | ---: | ---: | ---: | ---: |
| gust-1 | 1.602 / 0.301 | 91.910 / 90.473 | 149.097 / 121.660 | 186.373 / 138.410 |
| gust-2 | 1.611 / 0.314 | 92.162 / 90.998 | 149.685 / 122.436 | 187.591 / 137.825 |
| gust-3 | 1.988 / 0.369 | 108.674 / 104.818 | 176.414 / 142.621 | 221.201 / 160.966 |
| gust-4 | 1.996 / 0.369 | 108.630 / 103.862 | 178.433 / 144.860 | 224.581 / 165.043 |

The four-job, 64-object case improved 18–19% on all four VMs. With one job, the improvement was 26–27%. The four-executable case saved 1–4%. A small Zig shim is worthwhile on hosts with many compiler launches and limited cores. A separate installation step for every user is hard to justify for a two-millisecond saving on the workstation. Keep one installable program, with the Go implementation available when the lightweight shim cannot run.
