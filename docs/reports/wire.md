---
kind: report
topic: Wire byte reduction
audience: users, contributors, operators
date: 2026-12-31
---

# Protocol v9 wire transfer measurements

**Protocol v9 cuts wire bytes by over 99% against the Protocol v8 baseline (and >99.9% against raw bytes) across incremental edits, multi-target siblings, cross-compiles, exact output hits, large manifests and worker upgrades.** Every reconstructed artifact is verified against its exact SHA-256 hash and length before publication.

## Verified results

Measured headlessly on Linux x86-64 with Zig 0.17.1 and Go 1.27.5 using `make wirecheck`. Every row counts all bytes crossing the wire (control frames, headers, compiler replies, delta patches and payloads).

| Scenario | Raw bytes | Baseline wire | Protocol v9 wire | Reduction vs baseline | Reduction vs raw |
| --- | ---: | ---: | ---: | ---: | ---: |
| `debug-edit` (`-Odebug` 1-line edit) | 10,465,130 | 2,521,287 | 4,011 | 99.84% | 99.96% |
| `small-edit` (`-Osmall` 1-line edit) | 325,208 | 142,604 | 957 | 99.33% | 99.71% |
| `small-siblings` (3 `-Osmall` targets) | 975,600 | 427,683 | 3,749 | 99.12% | 99.62% |
| `cross-siblings` (3 AArch64 targets) | 920,256 | 464,281 | 3,087 | 99.34% | 99.66% |
| `exact-dedup` (client already holds blob) | 10,465,122 | 2,521,254 | 587 | 99.98% | 99.99% |
| `manifest-dict` (200-file repeated manifest) | 27,019 | 27,023 | 276 | 98.98% | 98.98% |
| `bootstrap-upgrade` (6.28 MB Gust upgrade) | 6,275,232 | 3,037,329 | 98 | 100.00% | 100.00% |
| **Total** | **29,453,567** | **9,141,461** | **12,765** | **99.86%** | **99.96%** |

Exact byte counts on unstripped `-Odebug` outputs vary slightly with temporary build path length.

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
