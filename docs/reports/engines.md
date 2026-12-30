---
kind: report
topic: implementation language and performance
audience: users, contributors
date: 2026-12-30
---

# Where Go and Zig save time

**Use Zig for the process started for each compiler action. Keep Go for the coordinator and workers.** The largest repeatable saving came from cutting the cost of repeated launches. On the four VMs, changing only that process reduced the median for 32 small client hits from 23.9 to 9.4 ms. For four real compilations the same change took 64.6 to 64.4 ms. The compiler dominates that case.

The [decision](../decisions/0002-implementation.md) covers packaging and future changes. The [real build comparison](shim.md) tests the shipped Go and Zig shims on the same production code. The experiments below use those two shims with **matched experimental coordinators and workers**. They let us replace one part at a time without having to build eight releases of Gust.

## Read the measurements

All variants run Zig 0.17.1 for a compilation. The three letters are the languages used for the **shim, coordinator and worker**, in that order. G means Go and Z means Zig. The mixed design is ZGG. All eight combinations were measured, including a Go shim with either or both server roles in Zig.

Each VM ran as its own build host for this table. Numbers are elapsed milliseconds from coordinator launch to exit, taking the median on each VM and then the median of those four values. This gives each machine equal weight. Each row used four slots. The small objects were 76,480 bytes each. A batch of four large debug objects was about 41.2 MB.

Bold marks the lowest of the three displayed columns. Among all eight, ZGZ had the lowest portable client-hit medians, at 8.5 ms for small objects and 21.9 ms for large objects. ZZG had the lowest tuned large-compile median, at 693.4 ms. Any apparent benefit from switching workers on client hits is confined to this fixture's process management.

### Portable builds on four Sortie machines

| Batch | Go only | Mixed | Zig only |
| --- | ---: | ---: | ---: |
| 32 small client hits | 23.9 | **9.4** | 9.9 |
| 32 small worker hits | 26.7 | **12.6** | 13.1 |
| 31 small client hits and one compile | 69.0 | **52.8** | 54.2 |
| 4 small compiles | 64.6 | 64.4 | **61.2** |
| 4 large client hits | 25.0 | **23.0** | 49.3 |
| 4 large worker hits | 53.4 | **52.7** | 99.4 |
| 3 large client hits and one compile | 335.3 | **331.8** | 403.1 |
| 4 large compiles | 704.7 | **702.1** | 762.2 |

The 32-thread workstation had the same broad pattern. Its medians for 32 small client hits were 14.8, 6.3 and 6.7 ms. Four large worker hits took 32.4, 30.9 and 64.2 ms respectively. For a real Gust build with 64 cached objects at four jobs the [measured difference](shim.md#workstation-results) was 61.4 ms with a Go shim versus 45.6 ms with a Zig shim. A tiny four-executable project warmed faster with standalone Zig.

### Isolate each role

To change one role at a time, pair variants from the same round and host with the other two roles fixed. Compute 100 × (1 − Zig time / Go time), take the median across rounds, then the median over the four possible settings of the other roles, then across VMs. A positive number means the Zig version spent less time. These figures use all eight designs. They can differ from simple ratios of the three columns above.

| Change from Go to Zig | Observed effect on the four VMs |
| --- | --- |
| Shim | 60.3% less time for small client hits, with host medians from 58.5% to 61.1%. Worker hits saved 51.8%, a partial rebuild saved 22.9% and four small compiles saved 2.6%. |
| Coordinator | 2.6% less time on small worker hits, 40.1% more on large worker hits. |
| Worker | 4.7% more time on small worker hits, 45.5% more on large worker hits. |

Both test engines eagerly launch four workers, including for client hits. Production Gust connects lazily, so the worker effect on client hits only reflects test startup and shutdown. For 32 small client hits the medians from launch until ready were 2.3, 2.3 and 1.5 ms. After that signal they were 21.5, 7.1 and 8.2 ms. Each interval is summarized separately, so the medians need not sum to wall time.

### CPU feature selection can reverse the result

The portable Go binary can choose CPU instructions at runtime. The portable Zig engine was built for the x86-64 baseline. We repeated the entire matrix with SHA and AVX2 enabled for the Zig coordinator and worker on machines supporting both. The shim and compiler target stayed unchanged. The Go-only row was remeasured in each series.

| Batch with tuned engines | Go only | Mixed | Zig only |
| --- | ---: | ---: | ---: |
| 32 small client hits | 25.8 | 10.5 | **7.5** |
| 32 small worker hits | 30.6 | 14.2 | **9.7** |
| 4 large client hits | 24.0 | 22.4 | **19.7** |
| 4 large worker hits | 51.6 | 50.5 | **39.1** |
| 4 large compiles | 712.7 | 706.9 | **702.2** |

With tuning, changing just the coordinator saved 13.8% on large worker hits. Changing just the worker saved 7.1%. The independent [fingerprinting](toolchain.md) and [hash and gzip](codecs.md) tests explain part of this sensitivity and include a Go run with the CPU features disabled. Small differences between runs do not establish a general language ranking.

The stripped x86-64 test engine containing both server roles was also smaller in Zig. The portable Zig file was 421,608 bytes and the Go file 2,936,992 bytes. Those sizes exclude the production launcher and Sortie integration. The deployed Zig shim was 266,048 bytes before embedding.

## What was checked

The [driver](../../scripts/enginebench/run.go) and [workload contract](../../scripts/enginebench/CONTRACT.md) define the same operation for both engines. The [archived data](engine-data.csv) contains 8,448 timed batches on five Linux x86-64 hosts, covering 152,064 shim calls, 93,632 client hits, 47,872 worker hits and 10,560 real compilations. Four VMs had four cores each. The workstation ran 24 small and 12 large rounds per combination and case. Each VM ran 16 and 8 respectively.

- The driver generated single-file fixtures, built reference objects with Zig outside the timer, seeded the specified cache levels, warmed each combination once and rotated the first combination each round. Even fresh compiles had access to a warm Zig global cache.
- The timed work includes process startup and exit, the socket relay and acknowledgment, reading and hashing source, worker pipes, cache verification and publication, and Zig when needed. Engine code uses Go 1.27.5 or Zig 0.17.1 in safe release mode. Each implementation uses its standard library.
- The driver checked counts and bytes, parsed the returned compiler messages, verified cache digests and compared the target, exported symbol and exact function bytes against the direct reference. Debug paths can legitimately differ. No object was executed. A missing fallback executable makes an accidental shim retry fail.
- The engines share a wire and cache format. Their internal parsing, memory reuse, scheduling and process APIs differ. The Go worker also decodes Zig input reports. Neither engine includes production dependency scanning, toolchain negotiation or output installation. See the [live production check](../cookbook/fleet.md) for those paths.

## Cross-machine comparisons

We also timed 256 batches across the live Sortie links. Both sessions tested all eight combinations in rotating order, with the [second series](engine-network-reverse.jsonl) starting from the reverse of the [first](engine-network.jsonl). Each cell below is a median in milliseconds for eight batches of four small objects.

| Batch | Go only | Mixed | Zig only |
| --- | ---: | ---: | ---: |
| Worker hits, first series | 1,776 | 1,238 | 1,019 |
| Worker hits, reversed | 1,672 | 1,485 | 1,489 |
| Fresh compiles, first series | 1,839 | 1,772 | 1,829 |
| Fresh compiles, reversed | 1,737 | 1,765 | 1,549 |

There is **no stable language winner on the live network**. For example, the mixed and all-Zig designs differed by 219 ms on the first worker-hit run and 4 ms in the other direction on the second. Each worker implementation used its own connection per host. Connection behavior and test order can outweigh differences in the engines.

The [network driver](../../scripts/enginebench/network.go) opened persistent Sortie streams on all four machines before timing and used the same local Go bridge for every design. It primed each worker cache. Fresh jobs changed a trailing comment to force new keys. It verified each response against the reference machine code. These batches include uncompressed object transfer. They exclude session bootstrap and provisioning. Production uses gzip, starts streams on demand and verifies toolchains. A first remote build can take several seconds longer. Use a local build for very small jobs when latency matters.

### Production connection setup

An independent [eight-pair comparison](handshake.json) timed `gust workers check` from launch through shutdown on four enrolled VMs. Each binary warmed the worker executable cache once. Queuing the compiler identity at startup removes a protocol exchange on an executable hit. The 0.3.0 median was 4.473 s and the new median was 4.487 s. The new path won four pairs. We measured no consistent wall-time gain on this gateway. The [worker comparison](../cookbook/verification.md#compare-worker-startup) checks every selected worker's status, compiler version and fingerprint.

## Reproduce

Read the archived results offline. The summary checks all 640 series and shows matched effects. Use `-view variants` for every combination, `-view effects` for the VM range or `-view hosts` for individual machines. Use `-metric ready` to measure launch through the coordinator's ready signal and `-metric after` for the remaining interval. The ready signal follows worker process creation. The workers may still be starting.

```sh
scripts/headless.sh go run ./scripts/enginesummary
```

Summarize each live series separately. This reads the archived records without contacting the workers.

```sh
scripts/headless.sh go run ./scripts/enginebench --analyze docs/reports/engine-network.jsonl
scripts/headless.sh go run ./scripts/enginebench --analyze docs/reports/engine-network-reverse.jsonl
```

On Linux x86-64 with Go 1.27.5 and Zig 0.17.1, build and verify all combinations on a small fixture. This is the deterministic correctness gate.

```sh
make enginecheck
```

For a local portable comparison, use 24 rounds per case.

```sh
make enginebench
```

For the full controlled suite, [enroll four trusted workers](../cookbook/sortie.md) with Zig 0.17.1. All five machines must support SHA and AVX2. The script creates a fresh directory and validates the eight logs before writing a new CSV. The unmodified Go controls also varied between sessions. Compare within each profile. The 12-round local large-object runs have an incomplete final rotation.

```sh
make engines
scripts/headless.sh bin/gust workers check
results=$(mktemp -d)
scripts/headless.sh scripts/enginebench/suite.sh --fleet "$results/controlled"
```

To repeat the transport comparison with the same allocation, use the separate network suite.

```sh
results=$(mktemp -d)
scripts/headless.sh scripts/enginebench/suite.sh --network "$results/network"
```

## Follow-up on the production coordinator

The [startup measurements](shim.md#workstation-results) showed a cost on every build, including when all actions hit. Once Zig has identified the selected installation, the host CPU query, toolchain verification and runner selection are independent. The revised launcher overlaps them and waits for all applicable checks before starting any build. A FIFO regression test proves the probes overlap without using speed as the pass condition.

The table shows 80 paired launches per workload on the workstation. Both executables used the same embedded Zig shim. The [comparison script](../cookbook/verification.md#compare-two-gust-revisions) used fresh private caches, warmed them first, alternated order, and verified matching action keys and artifact hashes outside the timer. These are separate runs from the earlier shim comparison.

| Zig and warm workload | Sequential median | Parallel median | Parallel p95 | Faster pairs |
| --- | ---: | ---: | ---: | ---: |
| [0.17.1](preflight-0.17.1.json), four executables | 25.054 ms | 16.314 ms | 17.455 ms | 80/80 |
| 0.17.1, one object | 13.803 ms | 10.281 ms | 12.032 ms | 79/80 |
| [0.16.0](preflight-0.16.0.json), four executables | 35.829 ms | 31.599 ms | 34.828 ms | 78/80 |
| 0.16.0, one object | 15.250 ms | 11.352 ms | 12.914 ms | 80/80 |
