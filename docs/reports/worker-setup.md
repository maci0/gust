---
kind: report
topic: connection latency and worker bootstrap costs after Gust 0.10.1
audience: contributors, operators
date: 2027-01-01
---

# Four workers shared one copy of the client binary

Four concurrent requests to save a missing patch base allocated **38,481 bytes**, down **99.86%** from 27,673,992. One request also used 99.48% fewer bytes but took 0.69 ms longer. These are allocations in one setup step. The 10,000× speed and 99% resource targets remain open for whole builds.

Separately, [queuing greetings while streams open](../designs/hot-path.md#cold-worker-setup) saved **273 ms** in the median pair of live four-worker connection checks. Both acknowledgments and toolchain verification still precede a job. The relay and compiler protocols are unchanged.

## Cancellation during a greeting

The [fleet failure](https://github.com/ywy50/gust/actions/runs/53142980186) on 2027-01-01 reached pool shutdown with a client and no transport. A [deterministic test](../../internal/fleet/bootstrap_test.go) cancels the context while writing the greeting and makes a complete peer reply available immediately. Before the fix this returned both a client and a cancellation error. The calling dial closed the transport on error, leaving the machine with a client that could neither be reused nor closed safely.

Exercise both a fresh and a reused worker with a buffered response. The test requires the original cancellation error, a full greeting write and no returned client.

```sh
scripts/headless.sh go test -race -count=100 ./internal/fleet -run '^TestCancelledGreetingDiscardsBufferedClient$'
```

## Worker command preparation

The [pool](../../internal/fleet/pool.go) copies worker names once and shares one complete validation across opens. Each later [destination check](../../internal/fleet/provider.go) compares the selected name at its enrollment index. Standalone commands still check the entire list. Both paths now preallocate the duplicate-name table.

[BenchmarkWorkerCommand](../../internal/fleet/scale_test.go) prepares the Sortie argument vector for the first name in an explicit list. Standalone validates every time, as the [previous worker path](../research/zig-and-scheduling.md#worker-reservations-and-enrollment) did. First includes pool construction, the private copy, validation and cancellation. Repeat reuses the validated pool. All three exclude list generation, file parsing, compiler work, process startup and network traffic.

Medians of five samples per case on a shared Ryzen 9 7950X, Linux x86-64, Go 1.27.5, three Go processors, 4 GiB headless scope. Each cell gives elapsed time and heap bytes allocated per command. At one million names, each full validation ran once per sample.

| Enrolled names | Standalone | First in pool | Repeat in pool |
| ---: | ---: | ---: | ---: |
| 4 | 346 ns / 80 B | 1.45 µs / 1,200 B | 80 ns / 80 B |
| 100,000 | 32.09 ms / 3,495,383 B | 32.72 ms / 5,102,186 B | 70 ns / 80 B |
| 1,000,000 | 411.94 ms / 55,921,480 B | 356.44 ms / 71,930,072 B | 57 ns / 80 B |

With four names, repeated preparation was 4.3× faster with the same allocation. At 100,000 and one million names, the repeat step alone exceeded 10,000× and cut allocation by over 99%. Startup still scales with enrollment. At one million names the private copy adds about 16 MB per pool, and first-command timings overlap. These measurements establish no whole-build speedup or savings on the wire.

To reproduce, run the [worker setup benchmarks](../cookbook/fleet.md#measure-worker-setup).

## Setup costs

Linux x86-64, Ryzen 9 7950X, Go 1.27.5, Zig 0.17.1, headless 5 GiB scopes and `GOMAXPROCS=4` for the benchmarks. Medians of five samples per revision. Ranges show wall time across those samples. The [benchmarks](../cookbook/fleet.md#measure-worker-setup) run without SSH or compiler processes.

| Operation | Median time (range) | Allocated bytes | Allocations |
| --- | ---: | ---: | ---: |
| One copy, previous | 5.13 ms (5.05–5.32) | 6,919,114 | 42 |
| One copy, shared writer | 5.81 ms (5.32–6.12) | 35,835 | 42 |
| Four requests, previous | 7.40 ms (7.30–7.45) | 27,673,992 | 171 |
| Four requests, shared writer | 6.32 ms (4.80–7.10) | 38,481 | 62 |
| Session + slot, previous | 129.4 µs (123–144) | 1,212,857 | 283 |
| Session + slot, pipelined | 129.9 µs (118–169) | 815,527 | 268 |

The copy test used the same packaged 6,910,112-byte Gust 0.10.1 executable, an empty destination on tmpfs and 12 iterations per sample. The [writer](../../internal/fleet/transport.go) checks length and SHA-256 before publishing. The benchmark verifies the resulting file outside the timer. Four simultaneous misses model direct connections. A gateway normally saves the binary before its worker sessions open.

The session benchmark opened 500 fresh worker connections per sample through an existing in-memory gateway. Both revisions transferred 2,161 bytes per operation across the gateway in both directions combined, including setup and stream closure. Allocation fell 32.8% across both peers. The latency ranges overlap. A separate earlier run after the greeting change alone measured 117.1 µs (111–226).

## Four live Sortie workers

With Zig 0.17.1, six alternating pairs of `workers check` compared the release with the greeting change alone (`653bab0`). Each run opened fresh connections through one SSH gateway, retaining compiler and binary caches after an untimed check of each executable. All four workers had to return the same compiler fingerprint. The candidate won all six pairs. Median wall time fell from 4.719 s (4.664–4.771) to 4.446 s (4.358–4.483), a 1.06× speedup. The median paired saving was 272.512 ms.

These figures exclude initial deployment. The first four-object run with the new greeting binary took 13.078 s despite four worker action hits. The release was already installed, so that sample has no matched deployment baseline. Multiple workers can still require separate binary uploads through the gateway.

## Four AArch64 objects

The [object fixture](../cookbook/fleet.md#verify-c-objects-in-zig-builds) compared plain Zig, packaged 0.10.1 (`16b84be`) and the packaged candidate (`978e03f`) with four jobs, forced remote placement for Gust and keepalive disabled. Each pair alternated which Gust ran first. Plain Zig ran before each Gust phase. The checker removed project outputs and the local Zig cache each time, retaining Zig's global cache. Each Gust run started with a fresh client store. Its clean restore and header edit retained that store.

The first phase used four distinct workers, the clean restore hit four client entries, and the edit hit three and dispatched one job. Each object matched plain Zig byte for byte. No unexpected retry or local compilation passed the trace checks. No foreign object ran.

### Empty simulated workers

Each Zig 0.17.1 cell is a median from three pairs, six samples for plain Zig. Wall times include the runner. Client CPU includes simulator subprocesses. RSS is the largest process, and block I/O is kernel-reported. Wire totals include accepted action traffic both ways, excluding bootstrap and greetings. The workers started without binaries, tool fingerprints, sources or action results. All first and edited actions compiled. The simulator used the installed compiler.

| Phase | Route | Wall ms (range) | CPU ms | RSS KiB | I/O KiB | Wire B |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Fresh | Plain | 483 (469–510) | 1,142.5 | 205,238 | 0 | 0 |
| Fresh | 0.10.1 | 1,620 (1,611–1,631) | 5,207 | 205,496 | 0 | 8,478 |
| Fresh | Candidate | 1,632 (1,579–1,638) | 5,149 | 202,876 | 0 | 8,519 |
| Restore | Plain | 482.5 (464–513) | 1,150.5 | 206,288 | 0 | 0 |
| Restore | 0.10.1 | 67 (67–69) | 180 | 30,084 | 0 | 0 |
| Restore | Candidate | 68 (66–69) | 171 | 31,460 | 0 | 0 |
| Edit | Plain | 487 (470–510) | 1,153 | 206,866 | 0 | 0 |
| Edit | 0.10.1 | 134 (129–137) | 325 | 66,844 | 0 | 995 |
| Edit | Candidate | 137 (133–144) | 341 | 67,036 | 0 | 1,147 |

Without network latency, the candidate's fresh median was 0.7% slower. Its restore and edit were 1 and 3 ms slower. The edit sometimes reached a worker that already held the source, explaining 17 versus 98 input bytes. One Zig 0.16.0 pair took 1,893 → 1,954 ms fresh, 864 → 868 ms restored and 953 → 930 ms edited.

### Populated live workers

Three Zig 0.17.1 pairs used four enrolled workers with existing compiler, binary, source and action caches. Each version had 11 worker hits in 12 initial actions and three hits in three edits. CPU and RSS exclude the live VMs. Median block I/O was zero in every row, with individual readings up to 3,612 KiB.

| Phase | Route | Wall ms (range) | CPU ms | RSS KiB | Wire B |
| --- | --- | ---: | ---: | ---: | ---: |
| Fresh | Plain | 505.5 (497–550) | 1,206 | 201,932 | 0 |
| Fresh | 0.10.1 | 6,262 (6,159–6,516) | 1,635 | 203,816 | 7,576 |
| Fresh | Candidate | 5,837 (5,816–5,961) | 1,626 | 208,652 | 7,576 |
| Restore | Plain | 529 (499–584) | 1,252 | 202,892 | 0 |
| Restore | 0.10.1 | 79 (75–86) | 135 | 27,356 | 0 |
| Restore | Candidate | 71 (68–73) | 124 | 27,444 | 0 |
| Edit | Plain | 532.5 (483–613) | 1,230.5 | 205,034 | 0 |
| Edit | 0.10.1 | 5,138 (5,135–5,244) | 148 | 29,268 | 868 |
| Edit | Candidate | 4,899 (4,868–4,930) | 142 | 29,312 | 868 |

Fresh builds were 1.07× faster than 0.10.1 but still took 11.5× as long as plain Zig for these tiny objects. Client peak RSS rose 2.4%. Each fresh and edited pair favored the candidate. A clean restore made no worker connections, so its observed variation cannot establish a handshake speedup. Both series ran on a shared client during other checks. No timing threshold determined correctness.

One Zig 0.16.0 live pair took 7,295 → 6,261 ms fresh, 847 → 895 ms restored and 5,998 → 5,739 ms edited. The release got zero initial worker hits and the candidate got two, so this verifies compatibility without isolating a speedup.

The full [fleet suite](../cookbook/fleet.md#read-the-result) passed offline on both versions and live on 0.17.1. The live run covered all four workers for native programs, tests and cross-targets. Its simulated outage retried locally once, and its invalid source returned Zig's error. Repeated requests on a retained session took 2.349 and 2.279 s, versus 5.987 s to connect and 5.406 s to reopen.

A new compilation still runs the real compiler. Gust can distribute independent jobs or avoid repeated compilation. A cache hit still checks inputs and restores verified outputs.

## Reproduce

Use the [fleet guide](../cookbook/fleet.md#measure-worker-setup) with `2b21f2f` for the previous session benchmark and `93bdbdb` for the previous cache benchmark. Both use the 0.10.1 implementation of the measured operation. Compare with `978e03f` using the same inputs. Keep the released executable in a separate directory.

```sh
baseline=$(mktemp -d)
BINDIR="$baseline" scripts/headless.sh scripts/release-install.sh v0.10.1
GUST_BUILD_SHIM=on make build
```

For the [paired connection check](../cookbook/verification.md#compare-worker-startup), set `GUST_CONFIG` to the absolute path of a private configuration containing only the four trusted, already enrolled workers.

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py "$baseline/gust" bin/gust --samples 6 --live-workers "$GUST_CONFIG"
```

Run the three graph pairs offline. Append `--live` to the checker invocation for the four enrolled sessions. Set `GUST_ZIG=zig16` for Zig 0.16.0.

```sh
for gust in "$baseline/gust" bin/gust bin/gust "$baseline/gust" "$baseline/gust" bin/gust; do
    scripts/headless.sh go run ./scripts/fleetcheck --c-objects --gust "$gust" || exit 1
done
```
