---
kind: report
topic: compiler shim implementation
audience: contributors
date: 2026-12-30
---

# Does a Zig shim speed up Gust?

The experiment changes just the executable that Zig's build runner starts for each compiler action. The coordinator, caches, worker executable, local socket protocol and outputs are identical. The Go variant invokes Gust itself. The Zig variant invokes a [separate native shim](../../internal/shim/shim.zig) built with runtime safety checks. Both forward the same compiler replies.

## Reproduce

Use Linux x86-64 with Zig 0.17.1 and Go 1.27.5. This builds both clients and the measurement tool, then checks them against a local socket server and warm real build graphs.

```sh
make shimbench
```

Run the same benchmark on each [enrolled Sortie worker](../cookbook/fleet.md#check-enrolled-sortie-workers) after the local build. This sends only the stripped programs and the authored fixtures. Each machine does its own timing so network delay stays outside the samples.

```sh
scripts/headless.sh bin/shimbench --fleet -samples 20 -starts 300
```

Measure the common Go code that runs once per invocation, independently of the choice of shim.

```sh
GUST_TEST_ZIG=zig scripts/headless.sh go test -run '^$' -bench BenchmarkPreflight -benchmem -benchtime=24x ./internal/zig
```

## Why these are corrected measurements

The prototype used a JSON request and read the response until EOF. A 256-byte JSON message plus its newline could leave the last byte unread on the coordinator. On Linux, closing that socket reset the connection. The coordinator had logged a hit, but the experimental Zig shim retried the compiler. Process tracing confirmed the extra execution. Discard the prototype timings for comparing languages.

The [current protocol](../../internal/shim/protocol.go) uses explicit lengths and an acknowledgment after delivery. A missing acknowledgment fails the comparison. [Boundary tests](../../internal/shim/protocol_test.go) exercise real requests with a deliberately missing fallback executable. The benchmark verifies a full 18 KiB relay response, every cache key and the absence of retries. Independently, the new preflight excludes C runtime trees from the pure Zig fingerprint. Both variants use this same optimization.

## Workstation results

The test ran 300 starts per shim and 24 builds per warm graph, rotating the starting implementation each round. Times below are medians in milliseconds on a 32-thread Linux x86-64 host. The standalone Zig column uses Zig's own warm cache. The others use the same Go coordinator and Gust cache.

| Workload | Go shim | Zig shim | Standalone Zig |
| --- | ---: | ---: | ---: |
| Start, relay, exit | 1.067 | 0.278 | — |
| 4 executables, four jobs | 25.377 | 23.612 | 13.750 |
| 64 objects, one job | 90.698 | 58.273 | 195.985 |
| 64 objects, four jobs | 61.363 | 45.642 | 97.660 |
| 64 objects, 16 jobs | 60.917 | 56.355 | 57.712 |

The four-job object graph was 26% quicker with the Zig shim. A project with four small executables paid more in fixed costs than it saved over standalone Zig. The warm fingerprint fell from 51.47 ms to 2.95 ms per lookup across 24 iterations. The target query cost 9.46 ms and locating Maker took 5.72 ms.

## Four-core VM results

Each Sortie VM ran as a standalone build host, with 300 starts and 20 warm builds per case. Normal remote work launches these shims on the client only. Each pair lists the Go and Zig medians in milliseconds. SSH time is outside the timed section.

| Host | One call | 4 executables, four jobs | 64 objects, four jobs | 64 objects, one job | 64 objects, 16 jobs |
| --- | ---: | ---: | ---: | ---: | ---: |
| gust-1 | 1.473 / 0.254 | 25.326 / 23.926 | 82.128 / 55.760 | 119.149 / 73.349 | 240.975 / 277.894 |
| gust-2 | 1.460 / 0.255 | 25.957 / 24.271 | 81.055 / 55.123 | 118.333 / 71.630 | 229.814 / 299.942 |
| gust-3 | 1.894 / 0.326 | 29.981 / 28.100 | 102.287 / 71.509 | 143.492 / 88.042 | 275.163 / 339.629 |
| gust-4 | 1.577 / 0.268 | 27.179 / 26.228 | 88.782 / 60.695 | 119.758 / 73.852 | 218.124 / 264.126 |

The Zig shim saved 30–32% with four jobs on 64 objects. At 16 jobs on four-core hosts, both implementations slowed down and the Go shim won. Gust preserves the project's chosen job count. Release builds embed the small Zig executable and keep a Go fallback. The [live fleet check](../cookbook/fleet.md) covers transfer, execution and failure behavior separately.
