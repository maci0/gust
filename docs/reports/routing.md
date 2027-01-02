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

### Two isolated workers

**Gust retrieved all 18 of the deliberately preloaded objects. The earlier scheduler retrieved 11 and recompiled seven.** These totals cover the three fresh-client cases below across three timing runs. Every object matched plain Zig. Neither route retried, passed through or compiled an object locally.

[Reproduce](../cookbook/fleet.md#check-worker-result-discovery) · [All 64 phase observations](zig-discovery-offline.csv). The original binary was `e84b9606fcc7`, the candidate and driver `06b7659cf1c1`. Each `cold` row starts a new run. For each binary the first three runs supply the times, then a fourth with `compiler_starts` populated supplies independent execution counts. The baseline ran first. Three earlier baseline invocations were rejected at the cold stage because they lacked the baseline-mode flag. They produced no comparison rows. None of the 64 complete phase observations was discarded.

| Fresh client case | Old hits / misses | New hits / misses | Old median ms | New median ms | Old CPU ms | New CPU ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Only B holds both | 3 / 3 | 6 / 0 | 898 | 607 | 2,060 | 1,175 |
| A and B hold addition | 4 / 2 | 6 / 0 | 649 | 587 | 1,294 | 1,178 |
| Reverse both lists | 4 / 2 | 6 / 0 | 642 | 624 | 1,314 | 1,219 |

With both objects on B, Gust used one session instead of two and sent no sources. Median elapsed time was 1.48× faster (898 / 607). Outer pipes fell from 3,293,847 to 5,139 bytes because A no longer needed a worker binary. That saving depends on a cold A. When A held addition, both routes used two sessions. Gust returned addition from A and multiplication from B on all six candidate runs. Avoiding another compile did not always reduce wire traffic. For these two cases the sum of the median action bytes sent and received rose from 4,879 to 7,614. Peak process RSS medians rose from 197,860 to 205,304 KiB for B alone and from 202,276 to 205,856 KiB in the overlap case.

| Other phase | Old median ms | New median ms | Result |
| --- | ---: | ---: | --- |
| Cold | 938 | 914 | Two compiles, 112 input bytes and one session on either route. The candidate sent 35,296 more outer pipe bytes during bootstrap. |
| Warm client | 41 | 42 | Two client hits, zero contacts and zero directory requests per run. |
| Seed A | 861 | 880 | One new addition object on each route. |
| Edit | 105 | 110 | One changed object, 56 input bytes and one client hit per run. |
| Damage | — | 633 | One confirmed stale entry, two fetches, one verified hit on B. |
| Repeat after damage | — | 600 | One fetch on B and no contact with A. |

The traced candidate started zero object compilers on all three fresh-client cases, damage and repeat. The traced baseline started one for B alone, one in the overlap case and zero in the reversed case. Both started two compilers cold, one to seed A, one on the edit and zero on warm client hits. Arrival order changes between runs. Three observations on a shared host cannot establish general timing or resource savings.

### Matching with simulated enrollment

[BenchmarkResultMatching](../../internal/fleet/discovery_test.go) resolved the first and last worker names in a numeric range with one extra explicit worker. It matched two requests, one with both choices, one with only the last. Each sample touched two positions. Numbers exclude initial validation, storage, network and compilation. Allocation counts are per pair. Only the worker positions were simulated.

| Range size | Three samples, ns per pair | Median ns | Heap bytes | Allocations |
| ---: | ---: | ---: | ---: | ---: |
| 2 | 427.9, 417.6, 411.6 | 417.6 | 920 | 7 |
| 10,000 | 480.0, 455.5, 466.4 | 466.4 | 936 | 9 |
| 100,000 | 490.1, 472.3, 468.4 | 472.3 | 952 | 9 |
| 1,000,000 | 497.3, 481.2, 515.7 | 497.3 | 952 | 9 |
| 10,000,000 | 506.4, 478.5, 472.9 | 478.5 | 952 | 9 |
| 100,000,000 | 474.0, 475.7, 485.2 | 475.7 | 960 | 9 |
| 1,000,000,000 | 479.6, 487.7, 483.2 | 483.2 | 960 | 9 |

The separate late-page test registered 1,025 copies and enrolled only the final location. Only that worker was contacted. [Worker read tests](../../internal/worker/result_test.go) distinguish a lost copy from a read error. The outage tests keep both reports after a connection failure while fetching the surviving copy through direct and gateway transports.

### Reading actual directory records

The [directory benchmark](../../internal/fleet/directory_cost_test.go) measured lookup and resolution of enrolled names separately from matching. It read real files in a temporary per-user directory. The positions in each numeric range were simulated. The first experiment used two action keys, two holders of the first result and one of the second. Each lookup made **one directory request, read three records and opened zero worker sessions** at every range size. The final explicit worker name was outside the range.

| Numeric range | Median µs per lookup | Heap bytes allocated | Allocations |
| ---: | ---: | ---: | ---: |
| 2 | 30.076 | 6,904 | 66 |
| 10,000 | 30.017 | 6,984 | 68 |
| 100,000 | 29.587 | 7,000 | 68 |
| 1,000,000 | 34.062 | 7,016 | 68 |
| 10,000,000 | 29.992 | 7,016 | 68 |
| 100,000,000 | 29.965 | 7,024 | 68 |
| 1,000,000,000 | 29.014 | 7,024 | 68 |

**More copies of one key do cost more to scan.** With a simulated range of 100 million and one extra name, reading all 1,025 copies required 65 page requests. Normally a verified copy can finish the search earlier. With exactly 16 copies the final request detects an empty page. Allocated bytes accumulate across the entire lookup. They do not measure peak live memory.

| One key, reported copies | Directory requests | Median µs for full scan | Median allocated bytes |
| ---: | ---: | ---: | ---: |
| 1 | 1 | 12.256 | 3,200 |
| 16 | 2 | 96.861 | 27,606 |
| 17 | 2 | 102.176 | 29,190 |
| 257 | 17 | 1,551.879 | 420,128 |
| 1,025 | 65 | 6,368.876 | 1,673,247 |

[All 36 observations](result-directory.csv) · [Reproduce the checks](../cookbook/performance.md#worker-directory-costs). On 2027-01-02, `72a0b36`, Linux x86-64, Ryzen 9 5950X, Go 1.27.5, four Go threads, three samples of 200 iterations with warm files on a temporary filesystem. Setup, publication, network, worker access, matching and compilation are excluded. The counts are deterministic. Times describe this host. An enrollment size of a billion positions does not establish service capacity on a billion connected machines.

### Compatibility checks

On 2027-01-02 the discovery worktree passed `GUST_TEST_ZIG=zig make check`, including race tests and the SIMD suite. The headless wrapper's resource-limit self-test reported no systemd user session and skipped the cgroup check. [Smoke tests](../cookbook/verification.md) passed with Zig 0.17.1 and 0.16.0. The [offline fleet](../cookbook/fleet.md#check-offline-first) passed on four stand-ins with 0.17.1 and two with 0.16.0, including session reuse, cross-compilation, local retry, changed inputs and header invalidation. The calculator discovery and portable include-order tests also passed under the race detector with Zig 0.16.0.

## Automatic allocation with a full client

**Can the scheduler give every ready worker a job?** Yes, when enough independent jobs reach it. The default Zig build can expose too few jobs when workers are enrolled by a numeric range. After 32 jobs filled the client, a range of 256 workers left room for 256 more jobs. A range of 257 left room for only **one**.

On 2027-01-02 we exercised the [automatic scheduler](../../internal/fleet/schedule.go) from `64b862d` with 32 occupied client slots and one ready stream per worker. With a backlog as large as the enrolled fleet, the scheduler assigned one job to **each** worker at every tested size. No worker got two jobs. The next job waited and took the slot that became free. All slots returned to the pool. These are counts from the scheduler, with simulated connections. No compiler ran in this test.

<details>
<summary>How many workers get a job in the first wave?</summary>

| Ready workers | With a numeric range | With explicit names | Idle with a range | With enough work supplied directly to the scheduler |
| ---: | ---: | ---: | ---: | ---: |
| 2 | 2 | 2 | 0 | 2 |
| 4 | 4 | 4 | 0 | 4 |
| 256 | 256 | 256 | 0 | 256 |
| 257 | 1 | 257 | 256 | 257 |
| 1,000 | 1 | 1,000 | 999 | 1,000 |
| 10,000 | 1 | 10,000 | 9,999 | 10,000 |
| 100,000 | 1 | 100,000 | 99,999 | 100,000 |
| 1,000,000 | 1 | 1,000,000 | 999,999 | 1,000,000 |

The [test](../../internal/fleet/pressure_test.go) held every assignment until the whole pool filled. It counted distinct busy workers at the [job limit](../../internal/fleet/route.go) minus 32, then continued supplying work. It also checked the first 50 jobs or the entire fleet if smaller, a queued job after saturation and release of every slot. The experiment used Linux x86-64, Go 1.27.5, one Go thread, one run per size and enrollment format. The full test used a 6 GiB headless limit and 256 tasks. The standard suite covers the boundary through 1,000 workers.

The range rule protects the initiator from starting millions of local compiler wrappers. Asking Zig to create one process per enrolled worker can exhaust the client. A scalable design needs to feed ready work to available workers while bounding client processes. This limit starts above 256 and cannot explain the [four-worker results](sustained-compilation.md).

Run the complete allocation check without a live provider.

```sh
GUST_HEADLESS_MEMORY=6G GUST_HEADLESS_TASKS=256 GUST_TEST_POOL_PRESSURE=1 GOMAXPROCS=1 scripts/headless.sh go test -count=1 -timeout=150s -run '^TestAutomaticPressure$' -v ./internal/fleet
```

</details>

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
