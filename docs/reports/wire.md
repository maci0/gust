---
kind: report
topic: Wire byte reduction
audience: users, contributors, operators
date: 2026-12-31
---

# Protocol v2 wire transfer measurements

**Protocol v2 cuts wire bytes by 99.89% against Protocol v1 (99.97% against raw bytes) across incremental edits, multi-target siblings, cross-compiles, exact output hits, large manifests and worker upgrades.** Total transfer across the seven verified scenarios dropped from **8,666,193 bytes** under Protocol v1 (`gzip.BestSpeed`, uncompressed JSON control frames and intermediate `*_zcu.o` files) to **9,476 bytes** under Protocol v2, with every reconstructed artifact SHA-256 verified and bit-for-bit identical.

## Verified results

Measured headlessly on Linux x86-64 with Zig 0.17.1 and Go 1.27.5 using `make wirecheck`. Every row counts all bytes crossing the wire (control frames, headers, compiler replies, delta patches and payloads).

| Scenario | Raw bytes | Protocol v1 wire | Protocol v2 wire | Reduction vs v1 | Reduction vs raw |
| --- | ---: | ---: | ---: | ---: | ---: |
| `debug-edit` (`-Odebug` 1-line edit) | 10,465,130 | 2,521,358 | 2,287 | 99.91% | 99.98% |
| `small-edit` (`-Osmall` 1-line edit) | 325,208 | 142,604 | 793 | 99.44% | 99.76% |
| `small-siblings` (3 `-Osmall` targets) | 975,600 | 427,683 | 3,047 | 99.29% | 99.69% |
| `cross-siblings` (3 AArch64 targets) | 920,256 | 464,281 | 2,597 | 99.44% | 99.72% |
| `exact-dedup` (client already holds blob) | 10,465,122 | 2,521,325 | 443 | 99.98% | 100.00% |
| `manifest-dict` (200-file repeated manifest) | 27,019 | 27,023 | 212 | 99.22% | 99.22% |
| `bootstrap-upgrade` (5.25 MB Gust upgrade) | 5,251,232 | 2,561,919 | 97 | 100.00% | 100.00% |
| **Total** | **28,429,567** | **8,666,193** | **9,476** | **99.89%** | **99.97%** |

Note that unstripped `-Odebug` output sizes vary slightly by temporary directory path length (see [reproducible builds](../cookbook/reproducible-builds.md)).

## What changed on the wire

1. **Pure-Go binary delta codec ([`internal/delta`](../../internal/delta/delta.go)).** A deterministic, standard-library hash-anchored `COPY`/`DIFF`/`EXTRA`/`SEEK` encoder with per-stream raw `flate` handles shifted addresses, relocations and DWARF offsets in ELF objects and executables without third-party dependencies.
2. **Client-advertised basis negotiation ([`internal/worker/basis.go`](../../internal/worker/basis.go)).** Clients track recent output and compiler-reply blobs in a bounded `basis.json` index and send compact 8-byte prefixes in `fetchReq`. Workers resolve prefixes in O(1) directly from their sharded `blobs/<hh>/` directories, sample the top candidates with `PickBestBase`, and pick whichever of raw, `flate`, or binary delta is smallest.
3. **Exact output and reply deduplication ([`internal/worker/wire.go`](../../internal/worker/wire.go)).** Before streaming outputs, clients skip any output or compiler-reply blob already verified in their local store. Large Zig stdio replies (which list hundreds of standard library paths) are content-addressed and delta-compressed rather than inlined as base64 JSON.
4. **Intermediate `*_zcu.o` / `*_zcu.obj` omission ([`internal/zig/compile.go`](../../internal/zig/compile.go)).** LLVM scratch object files left beside linked artifacts in Zig's digest directory are omitted from capture, saving 58% of logical output bytes on `-Osmall`/`-Osafe`/`-Ofast` builds.
5. **Dictionary-compressed compact control frames and solid input batches.** Wire actions omit repeated `ToolID`/`Version`, carry raw 32-byte hashes, and compress control frames using a 32 KiB sliding dictionary from the previous frame on the connection. Multi-file small input uploads stream as one solid `flate` batch.
6. **Worker-affinity scheduling and delta binary bootstrap ([`internal/fleet`](../../internal/fleet/pool.go)).** Idle slots prefer the worker that last built a target without delaying parallel dispatch, and `gust __patch` upgrades cached worker executables via binary delta patches while preserving remote `sha256sum` verification.

## Reproduce

From a Gust checkout on Linux x86-64 with Go 1.26+ and Zig 0.17.1:

```sh
make wirecheck
```

Pass `--json` to [`scripts/wirebench`](../../scripts/wirebench/main.go) for machine-readable output:

```sh
scripts/headless.sh go run ./scripts/wirebench --json
```
