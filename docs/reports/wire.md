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
