---
kind: report
topic: Wire byte reduction
audience: users, contributors, operators
date: 2026-12-31
---

# Protocol v9 wire transfer measurements

**Protocol v9 reduces wire bytes by 96–99.9% vs Protocol v8 for small edits, similar binaries, and already-cached outputs; cold first builds gain little, and real worker upgrades transfer ~1/3 the bytes.** Every reconstructed artifact verifies exact SHA-256 and length before publication.

## Verified results

Linux x86-64, Zig 0.17.1, Go 1.27.5 (`make wirecheck`, counting all wire bytes including control frames, headers, replies, patches, and payloads):

| Scenario | Raw B | v8 wire B | v9 wire B | vs v8 | vs raw |
| --- | ---: | ---: | ---: | ---: | ---: |
| `debug-edit` (`-Odebug` 1-line edit; range due to [Zig parallel IDs](../cookbook/reproducible-builds.md#known-upstream-compiler-limitations)) | 10,465,130 | 2,520,713 | 4,011–101,988 | 95.95–99.84% | 99.03–99.96% |
| `small-edit` (`-Osmall` 1-line edit) | 325,208 | 142,604 | 957 | 99.33% | 99.71% |
| `small-siblings` (3 `-Osmall` targets) | 975,600 | 427,683 | 3,749 | 99.12% | 99.62% |
| `cross-siblings` (3 AArch64 targets) | 920,256 | 464,281 | 3,087 | 99.34% | 99.66% |
| `exact-dedup` (client holds blob) | 10,465,122 | 2,521,254 | 587 | 99.98% | 99.99% |
| `manifest-dict` (200-file repeated manifest) | 27,019 | 27,023 | 276 | 98.98% | 98.98% |
| `bootstrap-upgrade` (version-label change only) | 6,725,792 | 3,248,658 | 98–78,011 | 97.60–100.00% | 98.84–100.00% |

Real upgrade from 0.8.0 to this revision: 920,080 B delta vs 2,833,240 B compressed upload (−68%).

## Incremental output processing

For a one-byte edit to a 256 KiB binary, encoding and framing verified bytes took **99.65% less time**. Both versions sent 49 bytes. Including store reads and SHA-256 checks reduced the improvement to **83.41%**.

| Benchmark stage | Baseline (ns/op) | Candidate (ns/op) | Time saved |
| --- | ---: | ---: | ---: |
| Encode and flush a verified output to a discard writer | 1,288,243 | 4,566 | 99.65% |
| Send from the store, including verification and framing | 1,585,474 | 263,085 | 83.41% |
| Encode and decode a delta in memory | 157,104 | 20,174 | 87.16% |

These overlapping measurements exclude SSH, network latency and compilation. The fixture uses deterministic pseudorandom bytes and one advertised base. Larger edits can still require indexing and whole-file compression. Cold transfers and live fleet speedups remain unmeasured.

On Linux amd64 with a Ryzen 9 9950X and Go 1.27.5, run the following at baseline `ec4116f` and the candidate. Alternate which revision runs first in each of five pairs and compare medians. The baseline isolates framing while retaining the previous compression order.

```sh
scripts/headless.sh go test ./internal/worker -run '^$' -bench WorkerTransfer -cpu 1 -benchtime 500ms
```

For larger patches the worker stops DEFLATE as soon as its output reaches the competing size. With a 1 KiB limit on the same 256 KiB input, the median compression attempt took 198,715 ns instead of 1,168,164 ns for unrestricted compression. This isolates the compression attempt and excludes delta generation.

```sh
scripts/headless.sh go test ./internal/worker -run '^$' -bench FlateBelow -cpu 1 -count 5 -benchtime 500ms
```

### Zig executable edits

Changing the Zig compass example from `east` to `sunrise` changes many regions of the executable. The encoder compares matching runs in blocks, commits long copies without rescanning them and reuses one anchor index per connection. The index contains at most 6 MiB of offsets. Each send still verifies the base.

These are medians from five alternating pairs of the same baseline with file inputs and `de39e89`. The host was also running checks, so compare within this series. The first frame builds an index. Subsequent frames reuse it when the same base is advertised. Sending includes store reads and SHA-256.

| Zig 0.17.1 mode | Stage | Before | After | Time saved |
| --- | --- | ---: | ---: | ---: |
| Debug | First frame | 91.304 ms | 10.391 ms | 88.62% |
| Debug | Reused index | 91.304 ms | 2.675 ms | 97.07% |
| Debug | Send with reused index | 103.728 ms | 18.583 ms | 82.08% |
| Small | First frame | 9.933 ms | 0.113 ms | 98.86% |
| Small | Reused index | 9.933 ms | 0.044 ms | 99.56% |
| Small | Send with reused index | 10.048 ms | 0.202 ms | 97.98% |

Debug frames grew from 2,400 to 2,403 bytes. Both small frames took 122 bytes. The 99% target remains open for full sends.

On a worker cache hit, `0625b42` keeps up to 16 MiB of verified output data for that request. In three runs comparing the two hit paths with the same encoder, median time to verify and send dropped from 17.310 to 12.381 ms for debug and from 0.236 to 0.172 ms for small. When the client requests no outputs, the snapshot still costs memory until the fetch arrives.

To measure your own pair, set both paths to nonempty files up to 64 MiB. The benchmark reads them before timing. For the table, build `examples/zig/src/east.zig` twice in a scratch copy with `zig build-exe src/east.zig -Odebug -femit-bin=out`, changing `src/east.txt` between builds. Save each output separately and repeat with `-Osmall`.

```sh
GUST_BENCH_BASE="$PWD/before" GUST_BENCH_TARGET="$PWD/after" \
  scripts/headless.sh go test ./internal/worker -run '^$' -bench WorkerTransfer -cpu 1 -benchtime 500ms
```

### Sender and receiver together

**Acceptance measure.** The goal is 99% less full sender and receiver time on real Zig outputs. No measured full transfer has reached that target.

`BenchmarkWorkerRoundTrip` forces a fetch over an in-memory stream between two stores. It times reading the output and base, generating a frame, reconstructing the result, verifying the hashes and publishing the destination blob. It checks complete frame consumption and compares the installed output with the original after timing. It excludes compilation, SSH, control messages and the decision to skip an existing blob.

Five alternating pairs on the same Zig files compared the baseline codec and worker at `ec4116f` with `0625b42`, using the same benchmark harness. All values are medians. The last column measures one SHA-256 pass over the target in memory, separately from the round trip.

| Mode | Baseline | Candidate | Time saved | One digest |
| --- | ---: | ---: | ---: | ---: |
| Debug | 89.859 ms | 22.835 ms | 74.59% | 4.008 ms |
| Small | 6.492 ms | 0.358 ms | 94.49% | 0.053 ms |

The 99% target allows 0.899 ms for debug and 0.065 ms for small. One debug digest alone exceeds that budget on this host. A fresh transfer verifies both the base and the result. Any further change must preserve those integrity checks.

#### Overlapping verification

At `1606e1a`, with two Go execution threads and buffers of at least 128 KiB, the sender checks the output while selecting and verifying a base. The receiver stages the decoded result while checking its base. Publication requires both SHA-256 checks to succeed. A regression test covers a corrupt base even when the patch alone supplies the correct output.

Five alternating pairs using the same files and baseline produced the following median round-trip times. The one-thread series ran alongside other checks and uses the serial path. Compare within rows.

| Go parallelism | Mode | Baseline | Candidate | Reduction |
| --- | --- | ---: | ---: | ---: |
| 1 | Debug | 85.507 ms | 31.185 ms | 63.53% |
| 1 | Small | 7.171 ms | 0.333 ms | 95.36% |
| 2 | Debug | 102.619 ms | 15.108 ms | 85.28% |
| 2 | Small | 7.170 ms | 0.337 ms | 95.30% |

In a separate two-thread comparison against the previous implementation, debug fell from 23.088 to 14.802 ms and small from 0.421 to 0.347 ms.

A second set of real worker outputs generated with the command below confirmed the shortfall. With two threads and five alternating pairs, debug fell from 86.702 to 15.931 ms (81.62%) and small from 6.655 to 0.346 ms (94.80%). Debug frames grew from 2,873 to 2,875 bytes. Small stayed at 122 bytes.

#### Bounded buffer reuse

Profiling the full debug transfer attributed 98% of allocated bytes to reading files and allocating the reconstructed output. At `157e074` the worker retains up to two spare buffers of at most 16 MiB each across connections. Every read checks the expected length and EOF. No file is accepted based on the old buffer contents.

The same worker outputs, two Go execution threads and five alternating pairs against `ec4116f` gave these medians. Allocation counts in bytes are per operation, including amortized setup. They exclude memory retained between operations.

| Mode | Baseline | Candidate | Time saved | Baseline bytes allocated | Candidate bytes allocated |
| --- | ---: | ---: | ---: | ---: | ---: |
| Debug | 95.832 ms | 13.598 ms | 85.81% | 60,379,576 | 968,770 |
| Small | 6.577 ms | 0.292 ms | 95.57% | 4,531,450 | 80,881 |

In a separate five-pair comparison against the previous implementation, buffer reuse reduced debug time from 20.608 to 14.635 ms and small from 0.361 to 0.297 ms. Compare within each series because system load varied.

The 99% budgets for this baseline are 0.958 ms and 0.066 ms. A single SHA-256 pass over the new outputs took 4.014 ms and 0.052 ms respectively, as medians of five runs. The sender checks the target before emitting its frame. The receiver checks the reconstructed target before publishing it. Those two checks alone exceed both budgets on this machine, even with base verification overlapped.

To create fresh pairs locally, run the headless worker check with a new directory. Debug binaries may contain temporary paths. Keep them out of version control. Use exactly the same files for both revisions and the same benchmark harness with each revision's production code.

```sh
make build
mkdir -p .scratch
scripts/headless.sh go run ./scripts/wirebench --save-pairs .scratch/wire-pairs
for mode in debug small; do
  GUST_BENCH_BASE="$PWD/.scratch/wire-pairs/$mode-east" \
  GUST_BENCH_TARGET="$PWD/.scratch/wire-pairs/$mode-sunrise" \
    scripts/headless.sh go test ./internal/worker -run '^$' -bench 'WorkerRoundTrip|OutputDigest' -cpu 1,2 -benchtime 500ms -count 5
done
```

## Kernel build

The Linux check uses stock x86-64 `defconfig`, a plain GCC reference and a cold build with one local worker process per stream. All streams share one worker cache. The reference transfer sends the exact source, header and output files for every remote GCC invocation, uncompressed and with no sharing across actions. It excludes the toolchain. The measured side also pays for worker bootstrap, compiler delivery, control messages, standard error and the remote shell command. There is no SSH framing or live fleet traffic in the local check.

Linux 6.19 with GCC 16.2.1 and binutils 2.47 produced 2,974 cold remote GCC actions across four streams with no retries or hits. The trace recorded zero local actions named for C sources. Kbuild orchestration, unsupported commands and linking stayed local and contribute no savings to the calculation.

| Byte count | Toward worker | From worker | Total |
|---|---:|---:|---:|
| Unshared files per action | 15,736,238,422 | 150,178,285 | 15,886,416,707 |
| Measured streams including setup | 82,469,195 | 32,066,823 | 114,536,018 |

This saves **99.279%** against sending each action's files in full. Existing Gust already shares files, so this percentage does not measure a change from an earlier release. All 3,034 object paths and SHA-256 hashes matched, as did `.config`, `System.map` and `vmlinux`. The linked kernel SHA-256 was `7cd8dd80a70f6533c95d0158803d866fc7420765495057f25523e6237353fca8`.

On 2027-01-01 the repeat with GCC 16.2.1 and binutils 2.47 matched the same kernel digest and **3,043 objects**. The first comparison exposed nine Kconfig host objects missing after `make clean`. Repeating `defconfig` before the second build restores those objects. The corrected cold run recorded 2,974 remote actions, zero local C actions and 114,736,851 stream bytes against 15,886,416,895 unshared bytes (99.278% saved).

On Linux x86-64 with the GCC kernel build prerequisites installed, set `KERNEL_ARCHIVE` to the path of a trusted source archive. The check creates a private directory under `.scratch`, runs two eight-job builds and checks the one-percent byte limit after comparing the linked kernel and the full object inventory.

```sh
make kernelwire KERNEL_ARCHIVE="$KERNEL_ARCHIVE"
```

To audit the saved run again, set `RUN` to the printed directory.

```sh
scripts/headless.sh bash scripts/kernelwire/check.sh --verify "$RUN/tree" "$RUN/ref" "$RUN/cold"
```

### Kernel and module comparison

On Linux x86-64 with the kernel prerequisites, Bubblewrap and a trusted source archive, compare a `tinyconfig` kernel with modules and the bitmap test module enabled. Set `KERNEL_ARCHIVE` to the tarball. Run in the background. Use `in` to build in the source tree, `out` for `O=`, `gcc` for GCC or `clang` for `LLVM=1` with a Clang-worker build. `KERNEL_JOBS` defaults to three. An optional `KERNEL_TOOLS` directory follows the system PATH for tools such as `bc`.

```sh
make build
scripts/headless.sh bash scripts/kernelwire/check.sh --kbuild gcc out bin/gust "$KERNEL_ARCHIVE"
```

To compare a cross-built kernel, install the [supported AArch64 GCC layout](../cookbook/traditional.md#workers-for-c-and-c). The audit checks both the saved target and the prefixed commands. Target code is never executed.

```sh
KERNEL_ARCH=arm64 KERNEL_CROSS_COMPILE=aarch64-linux-gnu- scripts/headless.sh bash scripts/kernelwire/check.sh --kbuild gcc out bin/gust "$KERNEL_ARCHIVE"
```

The checker keeps host tools local with an absolute host compiler and uses identical paths and fixed build metadata. It compares every `.o` and `.ko`, the configuration, kernel, symbol map and module order after a cold build and an unchanged rebuild. The [audit](../../scripts/kernelwire/kbuild.go) verifies the kernel and module ELF identities, matches C and assembly names and counts from Kbuild's saved commands to cold worker events and checks the second build for recompiled objects. Host `objtool` objects require the expected host compiler. The [assembly files embedding other outputs](../research/cpp-and-linkers.md#cross-gcc-and-separate-kbuild-output) stay local, `rmpiggy.S` on x86-64 and `vdso-wrap.S` and `empty_root.dtb.S` on AArch64.

Set `RUN` to the printed directory to repeat the artifact, placement and no-op checks without rebuilding.

```sh
scripts/headless.sh bash scripts/kernelwire/check.sh --verify-kbuild gcc "$RUN"
```

Linux 6.19 on 2027-01-01. The [isolated worker](#kernel-build) used three streams and fresh client and worker stores. All five builds matched plain Make, with no retries or hits. Every no-op preserved the object and module timestamps and inodes and compiled nothing.

| Compiler and target | Layouts | Objects | Modules | Remote C | Remote assembly | Local assembly |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| GCC 16.2.1 x86-64 | In-tree and separate | 566 | 1 | 478 | 31 | 1 |
| Clang 23.1.7 x86-64 | In-tree and separate | 566 | 1 | 478 | 31 | 1 |
| GCC 16.2.0 AArch64 | Separate | 525 | 1 | 455 | 26 | 2 |

Each x86-64 compiler produced the same kernel SHA-256 across its two layouts. GCC used `a375b5c` and LLVM used `5b85ab2`. The [real-mode assembly check](../research/clang-workers.md#kbuild-real-mode-assembly) caught four silently local LLVM actions before the repeated target fix. The AArch64 test used the cross tools listed [below](#aarch64-kernel-cross-build).

| Compiler and target | Kernel SHA-256 |
| --- | --- |
| GCC x86-64 | `742e88305bbfb26509f8fa90ca57078030bd3e5203784d3548aa3c63f7856ede` |
| Clang x86-64 | `0b34b5212d27fbd060fe99959bc186ee250886d9b86260d656576d41ea04a0bf` |
| GCC AArch64 | `a2bf5c9723d6f4deeb29580d143804434a2fbe915c186ad4ce1a95252ade5d9f` |

One three-job run per row. The separate-output x86-64 GCC run included the inventory check in the wrapped times. The LLVM and AArch64 runs used a second Linux x86-64 machine. Compare each row with its own plain build.

| Compiler and layout | Plain | Cold Gust | No-op Gust | Sent bytes | Received bytes | Unshared bytes | Saved |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| GCC separate | 38.57 s | 62.94 s | 1.26 s | 40,248,727 | 2,900,273 | 1,996,327,193 | 97.84% |
| GCC in-tree | 42.51 s | 61.33 s | 1.22 s | 40,264,377 | 3,171,461 | 1,975,660,678 | 97.80% |
| LLVM separate | 51.32 s | 80.23 s | 1.56 s | 111,057,899 | 3,011,985 | 1,995,209,676 | 94.28% |
| LLVM in-tree | 50.91 s | 78.36 s | 1.46 s | 111,116,736 | 3,277,281 | 1,977,729,314 | 94.22% |
| AArch64 GCC separate | 64.28 s | 84.51 s | 1.17 s | 36,770,216 | 2,865,766 | 2,324,121,681 | 98.29% |

The small comparison reports traffic separately from the full-size 99% gate above. Cold Gust builds took 1.31–1.63× the plain build time. New compilations still run the selected compiler. Restoring a cache hit still verifies inputs and outputs. Neither the 10,000× speed nor the 99% resource target was met.

### MIPS cross objects

On 2027-01-01, the [offline Make fixture](../cookbook/traditional.md#workers-for-c-and-c) with `mipsel-linux-gnu` GCC and G++ 16.1.0 sent 12 C and 12 C++ compilations to one isolated x86-64 worker. All 24 ELF32 little-endian MIPS objects and 24 depfiles matched plain Make. The clean replay hit the client 24 times. Editing the shared header sent all 24 compilations back to the worker and again matched plain Make. Both the Zig shim and Go fallback passed.

The Zig shim run sent 21,522 bytes and received 15,427 for initial actions, then sent 21,617 and received 7,883 after the edit. Replay used zero action bytes. These figures exclude toolchain and session setup. This compile-only comparison measures placement and parity. It establishes neither a 10,000× speedup nor 99% overall resource savings. A new compilation still runs GCC and each cache hit checks inputs and restores verified outputs.

### Live kernel placement

On 2027-01-01 four Sortie workers handled **2,974 actions** on Linux 6.19 x86-64 `defconfig` with GCC 16.2.1 and binutils 2.47. They handled 755, 740, 737 and 742 actions respectively, with zero cache hits, retries or local actions named for C sources. All 3,043 objects, the kernel, linked object, symbol map and configuration matched plain Make. The linked kernel digest matched the cold check above.

The first comparison used a reference in another directory. Debug paths differed in 42 real-mode and objtool objects. Rebuilding the reference at the same path made all 42 byte-identical without stripping or excluding anything.

With jq and one to four enrolled, trusted Sortie workers, run the following in the background. The script builds its own plain reference in the same directory because debug information embeds build paths. It defaults to two slots per worker, accepts `GUST_WORKER_SLOTS`, and uses two client slots and `GUST_ROUTE=remote`. Gust supplies the Make job count. The check compares every object and the four final artifacts, requires all enrolled workers, and rejects local C actions, retries, client hits and unavailable workers. It allows worker cache hits and reports them separately. Only the isolated cold check above measures complete stream traffic.

```sh
scripts/headless.sh bash scripts/kernelwire/live.sh --live bin/gust "$KERNEL_ARCHIVE"
```

To repeat the audit without contacting workers, set `LIVE` to the live run directory and `GUST_CONFIG` to the enrollment file used for that run.

```sh
scripts/headless.sh bash scripts/kernelwire/live.sh --verify "$LIVE" "$GUST_CONFIG"
```

### AArch64 kernel cross-build

The [offline Make comparison](../cookbook/traditional.md#workers-for-c-and-c) with the explicit `aarch64-linux-gnu` argument passed on 2027-01-01. Arch Linux GCC and G++ 16.2.0, binutils 2.47, glibc 2.44 and Linux API headers 7.0 were checksum-verified and mounted read-only in a private Bubblewrap overlay. The Zig shim sent 24 initial actions to an isolated worker, replayed all 24 locally and sent 24 after the header edit. All 12 C and 12 C++ ELF64 little-endian AArch64 objects and their depfiles matched plain Make each time. Nothing ran on the target.

On 2027-01-01, Linux 6.19 `defconfig` cross-built for `aarch64-linux-gnu` with GCC 16.2.0 and binutils 2.47. Two x86-64 Sortie workers with four slots each handled **4,314 actions** (2,191 and 2,123), including 92 worker-cache hits. All **4,518 objects**, `.config`, `System.map`, `vmlinux.o` and `vmlinux` matched plain Make at the same path. The AArch64 `vmlinux` SHA-256 was `727b88c772349fbbc3520e4869f582561c2dbfd8bf9c853e7923b0cf0e483a71`.

The first phase recorded 3,224 remote actions before the Sortie relays closed and 119 C actions fell back locally. Kbuild resumed in place after both workers reconnected and recorded another 1,090 remote actions. Two late kallsyms assembly actions fell back when a relay closed again. The artifact comparison passed and the strict placement check rejected the transport fallback.

The [cross-toolchain fixture](../cookbook/traditional.md#workers-for-c-and-c) separately matched 12 worker-built AArch64 objects and their depfiles against plain Make, restored 12 client hits, and verified remote placement and byte parity after a header edit.

During review on 2027-01-01 the same fixture ran with GCC 16.2.0, binutils 2.47 and four enrolled workers. It checked the machine type of every cross object. The workers handled 3, 4, 3 and 2 actions initially and three each after the header edit. Replay restored all 12 on the client. The native C and C++ control restored all 24 and used all four workers for the first and edited builds. The worker stores were retained, so remote placement can include worker hits.

Run the comparison in the background with the x86-64 kernel prerequisites, `aarch64-linux-gnu-gcc`, cross binutils, GNU readelf, jq and a trusted kernel archive. The launcher keeps the build home private and uses Sortie's existing local state and SSH key lookup. An absolute host compiler keeps host actions outside the cross-compiler placement count. The verifier checks the reference ELF machine, compares artifacts, then reconciles a positive Kbuild `CC` object count with the trace. It permits one local `configs.c` action with the exact diagnostic for the embedded `kernel/config_data.gz` because GCC's dependency scan omits the `.incbin` input.

```sh
GUST_WORKER_SLOTS=4 KERNEL_ARCH=arm64 KERNEL_CROSS_COMPILE=aarch64-linux-gnu- \
  scripts/headless.sh bash scripts/kernelwire/live.sh --live bin/gust "$KERNEL_ARCHIVE"
```

To separate the plain reference from the worker run, prepare it once. The preparation records the target in `ref/target`. The comparison restores the compiler prefix and refuses to overwrite an existing trace.

```sh
LIVE=$(KERNEL_ARCH=arm64 KERNEL_CROSS_COMPILE=aarch64-linux-gnu- scripts/headless.sh bash scripts/kernelwire/check.sh --prepare "$KERNEL_ARCHIVE")
scripts/headless.sh bash scripts/kernelwire/live.sh --compare bin/gust "$LIVE"
```

The [offline audit](#live-kernel-placement) needs no cross environment. Older references without target metadata use the machine in `ref/vmlinux`. Conflicting metadata or explicit settings fail. [Regression fixtures](../../scripts/kernelwire/main_test.go) reject empty C inventories, wrong architectures, missing actions and repeated configuration exceptions. The full kernel figures above come from the original run. The review repeated the live Make fixtures and the saved-run logic on synthetic kernels.

## What changed on the wire

1. **Pure-Go binary delta ([`internal/delta`](../../internal/delta/delta.go)):** stdlib hash-anchored `COPY`/`DIFF`/`EXTRA`/`SEEK` + raw `flate` handling shifted ELF/DWARF offsets.
2. **Client basis negotiation ([`internal/worker/basis.go`](../../internal/worker/basis.go)):** bounded `basis.json` sends 8-byte prefixes in `fetchReq`; workers resolve O(1) in `blobs/<hh>/`, select via `PickBestBase`, and send smallest of raw/`flate`/delta.
3. **Exact output/reply dedup ([`internal/worker/wire.go`](../../internal/worker/wire.go)):** skips locally cached outputs and content-addresses/deltas large Zig replies instead of base64-inlining.
4. **Omit `*_zcu.o`/`*_zcu.obj` ([`internal/zig/compile.go`](../../internal/zig/compile.go)):** skips LLVM scratch objects (~58% logical output savings on `-Osmall`/`-Osafe`/`-Ofast`).
5. **Dictionary control frames & solid input batches:** 32 KiB sliding-dictionary control frames + single `flate` stream for small input uploads.
6. **Delta worker bootstrap ([`internal/fleet/transport.go`](../../internal/fleet/transport.go)):** patches predecessor worker binaries via `gust __patch` with `sha256sum` verification.

## Reproduce

Linux x86-64, Go 1.26+, Zig 0.17.1 ([`scripts/wirebench`](../../scripts/wirebench/main.go)):

```sh
make wirecheck
scripts/headless.sh go run ./scripts/wirebench --json
```
