---
kind: report
topic: compiler shim implementation
audience: contributors
date: 2026-12-30
---

# Does a Zig shim speed up Gust?

Compares Go vs safety-checked [Zig shim](../../internal/shim/shim.zig) under identical coordinator, cache, protocol, and outputs. (Earlier JSON-over-EOF prototype timings are invalid because unread trailing bytes caused Linux socket resets and silent local retries; the [current length-prefixed + ack protocol](../../internal/shim/protocol.go) and [protocol_test.go](../../internal/shim/protocol_test.go) fail on missing acks or retries, and both variants share the filtered pure-Zig fingerprint.)

## Reproduce

Linux x86-64, Zig 0.17.1, Go 1.27.5 (fleet mode runs locally on each [enrolled worker](../cookbook/fleet.md#check-enrolled-sortie-workers) excluding SSH):

```sh
make shimbench
scripts/headless.sh bin/shimbench --fleet -samples 20 -starts 300
GUST_TEST_ZIG=zig scripts/headless.sh go test -run '^$' -bench BenchmarkPreflight -benchmem -benchtime=24x ./internal/zig
```

## Workstation results

300 starts/shim, 24 rotated warm builds, 32-thread Linux x86-64 (medians in ms):

| Workload | Go shim | Zig shim | Standalone Zig |
| --- | ---: | ---: | ---: |
| Start, relay, exit | 1.067 | 0.278 | — |
| 4 executables (`-j4`) | 25.377 | 23.612 | 13.750 |
| 64 objects (`-j1`) | 90.698 | 58.273 | 195.985 |
| 64 objects (`-j4`) | 61.363 | 45.642 | 97.660 |
| 64 objects (`-j16`) | 60.917 | 56.355 | 57.712 |

Zig shim saved 26% on 64 objects at `-j4`; tiny 4-binary projects paid more fixed cost than standalone Zig. Warm preflight: fingerprint 51.47→2.95 ms, target query 9.46 ms, Maker lookup 5.72 ms.

## Four-core VM results

300 starts, 20 rotated warm builds per Sortie VM (Go / Zig medians in ms):

| Host | 1 call | 4 exes (`-j4`) | 64 objs (`-j4`) | 64 objs (`-j1`) | 64 objs (`-j16`) |
| --- | ---: | ---: | ---: | ---: | ---: |
| gust-1 | 1.473 / 0.254 | 25.326 / 23.926 | 82.128 / 55.760 | 119.149 / 73.349 | 240.975 / 277.894 |
| gust-2 | 1.460 / 0.255 | 25.957 / 24.271 | 81.055 / 55.123 | 118.333 / 71.630 | 229.814 / 299.942 |
| gust-3 | 1.894 / 0.326 | 29.981 / 28.100 | 102.287 / 71.509 | 143.492 / 88.042 | 275.163 / 339.629 |
| gust-4 | 1.577 / 0.268 | 27.179 / 26.228 | 88.782 / 60.695 | 119.758 / 73.852 | 218.124 / 264.126 |

Zig shim saved 30–32% at `-j4` on 64 objects; at `-j16` (oversubscribed 4 cores) Go shim won. Releases embed the Zig shim and retain Go fallback ([fleet.md](../cookbook/fleet.md)).
