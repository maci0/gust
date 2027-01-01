---
kind: report
topic: local, remote and automatic routing
audience: contributors, operators
date: 2026-12-31
---

# When workers make a Zig build faster

The original [debug comparisons](#debug-builds) made `auto` the default. A short burst with a cold gateway exposed a different cost. Opening SSH could delay the build even when every compiler ran on the client.

## Discovering Zig results

**Controlled diagnostic, 2027-01-02.** Can a fresh client retrieve two existing objects without compiling, even when the first enrolled worker lacks one or both? Keep these deliberately prepared caches separate from the [100-pair automatic comparison](worker-cache-discovery.md). Compare `e84b960` and the discovery branch, three fresh runs per version plus one traced run per version counting worker compiler starts. Repeat the [matching simulation](../../internal/fleet/discovery_test.go) three times with 100 ms benchmark samples on one Go processor. Early fixture development runs are excluded.

The [offline fixture](../../scripts/fleetcheck/discovery_test.go) runs the client, provider and two real worker binaries on one shared Linux x86-64 Ryzen 9 7950X host. Use Go 1.27.5, the embedded Zig shim, Zig 0.17.1, `GOMAXPROCS=3` on the driver, two build jobs, one slot per worker, forced remote placement and no kept sessions. The client inherits the populated Zig global cache. Each run gives the workers isolated empty homes. Use the calculator's [addition and multiplication](../../examples/zig-objects) with stripped small objects installed separately. Compare each against plain Zig. Require exact keys on replay, changed bytes and a new key on a same-size edit, correct worker traces, no retries or pass-throughs and no contacts for client hits.

| Phase | Starting state |
| --- | --- |
| Cold | Only B enrolled, empty worker and client stores |
| Warm | New checkout with the same client store |
| Only B | New checkout and client store, both objects on B, empty A listed first |
| Seed A | Empty A compiles addition alone, B retains both objects |
| Overlap | Fresh client, B listed first, addition on A and B, multiplication only on B |
| Reverse | Restore A's seed state, reverse graph declaration and enrollment order, new client |
| Edit | Reuse the previous client store, replace `a + b` with `a - b` and check a new addition object |
| Damage and repeat | Candidate only. Replace A's addition blob with same-length zeros. A fresh client must recover from B, then the next client must contact only B. |

Count verified hits and misses per object. Record median wall time, CPU time including simulated workers, largest process RSS, block reads and writes, input and output bytes, action wire bytes and provider pipe bytes. Pipe counts include bootstrap and handshakes, exclude command arguments, diagnostics and OS framing. Direct directory operations use local disk. Record actual compiler starts separately through `strace` to avoid mixing tracing overhead with timings. These trials do not estimate live network performance.

## Short queues after 0.10.1

On 2027-01-01, four debug programs with two local slots took **1.52 s instead of 2.63 s** with the [initial gateway delay](../designs/scheduling.md#short-zig-queues-on-a-cold-gateway). Fresh builds improved 1.73× across medians and won all three pairs, still 1.4% slower than local Gust and 20.6% slower than plain Zig.

[Repeat the comparison](../cookbook/performance.md#measure-cold-gateway-demand) with `891f1cb` and the scheduler in `ce80c53`. Linux x86-64, Ryzen 9 7950X, Go 1.27.5, Zig 0.17.1, embedded shims, 3 GiB headless scope, `GOMAXPROCS=3`, four enrolled Sortie workers behind one SSH gateway, keepalive off. Three rotating rounds per route ran on a shared client. Fresh projects and Gust stores inherited a populated Zig global cache. Worker stores remained intact. The benchmark checks compile counts and runs the first program after each phase.

| Phase | Previous auto | New auto | Local Gust | Plain Zig |
| --- | ---: | ---: | ---: | ---: |
| Fresh | 2,632.5 ms | 1,522.8 ms | 1,502.0 ms | 1,262.7 ms |
| Warm | 11.5 ms | 10.0 ms | 10.5 ms | 17.6 ms |
| Clean restore | 81.5 ms | 72.9 ms | 63.3 ms | 1,376.9 ms |
| One edit | 349.5 ms | 325.8 ms | 330.4 ms | 344.9 ms |

Each automatic route compiled four programs locally when fresh. Warm and clean runs hit four entries, then one edit hit three and recompiled one. Neither route retried. A forwarding wrapper counted three SSH launches on the previous route and zero on the new one, recording only which revision launched the process. The new summaries confirmed zero reservations throughout. Both routes had zero completed worker actions, so accepted action bytes alone miss this difference. Bootstrap wire bytes were not measured.

Client medians for automatic builds, previous → new. RSS is the largest single process. Disk writes use kernel block accounting.

| Phase | CPU ms | RSS MiB | Written MiB |
| --- | ---: | ---: | ---: |
| Fresh | 4,485 → 4,360 | 210.0 → 208.5 | 244.2 → 237.5 |
| Warm | 17.9 → 16.7 | 14.3 → 14.5 | <0.1 → <0.1 |
| Clean restore | 87.6 → 82.3 | 14.2 → 14.1 | 0.1 → 0.1 |
| One edit | 729 → 686 | 161.9 → 164.9 | 36.2 → 36.2 |

Fresh client CPU fell 2.8% and disk writes fell 2.7%. The other phases never overflowed, so their differences do not establish a scheduling benefit. Neither the 10,000× speed nor the 99% resource target was met. A fresh compilation still runs Zig. A cache hit still checks inputs and restores verified outputs.

### When the queue grows

[Simulated-clock tests](../../internal/fleet/gateway_queue_test.go) check immediate dispatch on a longer queue, a fixed deadline across arrivals, cancellation, failed opens, fallback and reuse. A small queue of long jobs may start remote work up to one second later. Wider throughput comparisons remain open.

The [live fleet check](../cookbook/fleet.md#check-enrolled-sortie-workers) used the same compiler and all four workers. With four jobs and one local slot, automatic routing returned three local results and one worker cache hit, then four client hits. Forced remote placement assigned the four initial programs to four distinct workers, two worker hits and two compilations. The run verified native results, four tests, AArch64 outputs, both caches, header invalidation, retained sessions and a single local retry during a simulated outage.

## Method

[routebench](../../scripts/routebench/main.go) generated fresh Zig 0.17.1 programs (JSON/sort/format; zero cache hits) on a 32-thread Ryzen 9 7950X client with 4 Sortie VMs over internet, rotating routes per round and asserting exact compile counts (`none` = local only, `remote` = all-remote, `auto` = local-first overflow, `-N` = local concurrency cap).

## Debug builds

| Programs | Route | Sessions | Median | Rounds |
| ---: | --- | --- | ---: | ---: |
| 1 | `none` / `auto` | Closed | 0.88 / 0.87 s | 2 |
| 48 | `none` / `auto` | Closed | 2.25 / 2.17 s | 2 |
| 24 | `none-4` / `auto-4` / `remote` | Open | 2.79 / **2.26** / 32.56 s | 2 |

Debug outputs are ~12.6 MB (~0.5 s local compile), so download time exceeds local compilation; sub-second deltas are within 2-round noise.

## Release builds (`-Doptimize=ReleaseFast`)

Single round of 16 programs (~10 s client compile each, small output), open sessions:

| Route | Time | Local | Remote |
| --- | ---: | ---: | ---: |
| `none-4` | 51.5 s | 16 | 0 |
| `auto-4` | **37.5 s** | 12 | 4 |

**Four workers cut 27%** here (before overtaking existed, `auto-2` took 31.0 s vs `none-2` 29.7 s on 6 programs because workers took ~25 s vs client ~10 s). Workers pay off on CPU-heavy compiles with small outputs.

## Compilers on the client

3 rounds × 32 debug programs disproved capping local slots at CPUs/4, establishing 1 slot per CPU:

| Local slots | 2 | 4 | 8 | 16 | 32 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Median wall | 5.37 s | 3.38 s | 2.36 s | 1.82 s | **1.68 s** |
| Client CPU | 19.9 s | 21.2 s | 23.7 s | 26.9 s | 29.6 s |
