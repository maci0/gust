---
kind: report
topic: Wire byte reduction
audience: users, contributors, operators
date: 2026-12-31
---

# Protocol v9 wire transfer measurements

**Protocol v9 cuts wire bytes by 96 to 99.9% against the Protocol v8 baseline for small edits, similar programs and outputs that the client already has. The first transfer of a new program gains little, and a real worker upgrade needs about a third of the bytes.** Every reconstructed artifact is verified against its exact SHA-256 hash and length before publication.

## Verified results

Measured headlessly on Linux x86-64 with Zig 0.17.1 and Go 1.27.5 using `make wirecheck`. Every row counts all bytes crossing the wire (control frames, headers, compiler replies, delta patches and payloads).

| Scenario | Raw bytes | Baseline wire | Protocol v9 wire | Reduction vs baseline | Reduction vs raw |
| --- | ---: | ---: | ---: | ---: | ---: |
| `debug-edit` (`-Odebug` 1-line edit) | 10,465,130 | 2,520,713 | 4,011 to 101,988 | 95.95 to 99.84% | 99.03 to 99.96% |
| `small-edit` (`-Osmall` 1-line edit) | 325,208 | 142,604 | 957 | 99.33% | 99.71% |
| `small-siblings` (3 `-Osmall` targets) | 975,600 | 427,683 | 3,749 | 99.12% | 99.62% |
| `cross-siblings` (3 AArch64 targets) | 920,256 | 464,281 | 3,087 | 99.34% | 99.66% |
| `exact-dedup` (client already holds blob) | 10,465,122 | 2,521,254 | 587 | 99.98% | 99.99% |
| `manifest-dict` (200-file repeated manifest) | 27,019 | 27,023 | 276 | 98.98% | 98.98% |
| `bootstrap-upgrade` (the same Gust source, built with another version label) | 6,725,792 | 3,248,658 | 98 to 78,011 | 97.60 to 100.00% | 98.84 to 100.00% |

Two debug builds of the same source always differ, because [Zig numbers symbols in parallel](../cookbook/reproducible-builds.md#known-upstream-compiler-limitations). That is why the first row is a range.

The last row checks the mechanism, not an upgrade between releases. From the released 0.8.0 to the code of this report, the patch had 920,080 bytes, compared with 2,833,240 for a complete compressed upload. That is 68% less.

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

Changing the Zig compass example from `east` to `sunrise` changes many regions of the executable. The encoder compares long matching runs in blocks and reuses compression writers for short delta streams at the same compression level. Here are median framing times over three alternating pairs on the same host against the same baseline with the file-input benchmark added.

| Zig 0.17.1 mode | Before | After | Time saved | Frame bytes in both runs |
| --- | ---: | ---: | ---: | ---: |
| Debug | 62.885 ms | 4.863 ms | 92.27% | 2,400 |
| Small | 7.643 ms | 0.091 ms | 98.81% | 122 |

To measure your own pair, set both paths to nonempty files up to 64 MiB. The benchmark reads them before timing. For the table, build `examples/zig/src/east.zig` twice in a scratch copy with `zig build-exe src/east.zig -Odebug -femit-bin=out`, changing `src/east.txt` between builds. Save each output separately and repeat with `-Osmall`.

```sh
GUST_BENCH_BASE="$PWD/before" GUST_BENCH_TARGET="$PWD/after" \
  scripts/headless.sh go test ./internal/worker -run '^$' -bench WorkerTransfer/frame -cpu 1 -benchtime 500ms
```

## What changed on the wire

1. **Pure-Go binary delta codec ([`internal/delta`](../../internal/delta/delta.go)).** A deterministic, standard-library hash-anchored `COPY`/`DIFF`/`EXTRA`/`SEEK` encoder with per-stream raw `flate` handles shifted addresses, relocations and DWARF offsets in ELF objects and executables without third-party dependencies.
2. **Client-advertised basis negotiation ([`internal/worker/basis.go`](../../internal/worker/basis.go)).** Clients track recent output and compiler-reply blobs in a bounded `basis.json` index (for both Zig and Rust actions) and send compact 8-byte prefixes in `fetchReq`. Workers resolve prefixes in O(1) directly from their sharded `blobs/<hh>/` directories, sample the top candidates with `PickBestBase`, and send whichever of raw, `flate`, or binary delta is smallest.
3. **Exact output and reply deduplication ([`internal/worker/wire.go`](../../internal/worker/wire.go)).** Before streaming outputs, clients skip any output or compiler-reply blob already verified in their local store. Large Zig stdio replies (which list hundreds of standard library paths) are content-addressed and delta-compressed rather than inlined as base64 JSON.
4. **Intermediate `*_zcu.o` / `*_zcu.obj` omission ([`internal/zig/compile.go`](../../internal/zig/compile.go)).** LLVM scratch object files left beside linked artifacts in Zig's digest directory are omitted from capture, saving ~58% of logical output bytes on `-Osmall`/`-Osafe`/`-Ofast` builds.
5. **Dictionary-compressed control frames and solid input batches.** Control frames compress with a 32 KiB sliding dictionary from the previous frame on the connection, and multi-file small input uploads stream as one solid `flate` batch.
6. **Delta worker-binary bootstrap ([`internal/fleet/transport.go`](../../internal/fleet/transport.go)).** Remote bootstrap advertises a patch-capable predecessor binary when present and upgrades via `gust __patch` binary deltas while preserving remote `sha256sum` verification.

## Reproduce

From a Gust checkout on Linux x86-64 with Go 1.26+ and Zig 0.17.1:

```sh
make wirecheck
```

Pass `--json` to [`scripts/wirebench`](../../scripts/wirebench/main.go) for machine-readable output:

```sh
scripts/headless.sh go run ./scripts/wirebench --json
```
