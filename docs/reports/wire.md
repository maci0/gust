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
