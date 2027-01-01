---
kind: design
topic: larger Zig projects
audience: contributors
status: in progress
---

# Prove Gust on real Zig projects

## Goal

Measure exact hit/pass coverage across realistic Zig graphs, catch coverage regressions, and prioritize missing eligible cases.

## Current behavior

The [generator](../../scripts/projectcheck/generate.go) adds a mixed graph alongside the four-binary [smoke test](../../examples/zig/build.zig) and independent [routing benchmark](../../scripts/routebench/main.go). Its [build script](../../scripts/projectcheck/build.zig) uses a compiled generator and a real local archive fetched by Zig, so it can run offline.

## Design

### Generated project

`scripts/projectcheck` deterministically generates a project from `(seed, size)` (default 8; benchmarks 64/256):
- All numbered programs import a shared module with a five-deep import chain and text/binary embeds. The first also reads generated code, build options, a local dependency and a fetched package under `zig-pkg`.
- Other actions cover a static and a shared library with a consumer, a C source with a system library ([Linux client cache](zig-c-code.md)), a computed embed, and unit tests with a toggleable failure. Inputs include spaces and non-ASCII filenames.

### Expected coverage & phases

Identify each pass-through by its reason and the artifact name Zig supplied in the graph command. A compiler action can fail planning before the planner reaches `--name`. In that case the shim handler can still include an unambiguous, path-free name in the existing JSON `pass` event. The field is optional for unnamed actions. Compare the actual name and reason together so swapped fallback reasons cannot pass the check.

Maintain an exact table of expected `hit`/`local`/`remote`/`pass` counts + reasons per phase (updated in the same commit whenever coverage changes): plain reference build, cold Gust build, clean rebuild (all eligible hit), shared-module edit, generator-input edit, build-option change, no-op `build.zig` edit, add/remove module, deleted installed file, failing test, and syntax error. Run at `-j1` and `-j16` on both supported Zig versions, offline simulated workers, and opt-in live workers.

### Targets & output comparison

The [object check](../../scripts/projectcheck/cross.go) inspects relocatable AArch64 Linux ELF, AArch64 macOS Mach-O, x86-64 Windows COFF and WebAssembly without running them. It checks the exported symbol, deletes each object and verifies a byte-identical restore. The native graph uses stripped small builds, an explicit Linux x86-64 target for the two libraries and a relative loader search path for their consumer. Two plain builds at the same path must agree. Compare every installed byte, including the archive index and member names, across local and worker builds. Run every native program and check the expected result after each edit.

## Settings

No Gust settings are needed. See the [verification guide](../cookbook/verification.md#generated-zig-projects) for checker options.

## Failure handling

Fail fast on first mismatch, printing phase, seed, unexpected events, and reproduction command inside [headless limits](../cookbook/headless.md#resource-limits), cleaning only its temp dir.

## Implementation steps

1. Deterministic generator + test.
2. Plain vs local Gust output comparison.
3. Coverage table + all edit phases.
4. Job counts, second Zig version, foreign targets.
5. Simulated and live workers.
6. Wire `make projectcheck` into release rehearsal.
7. Profile public Zig projects for pass-through time loss.
8. Implement highest-impact missing cases (C/`@cImport` via [cpp-workers.md](cpp-workers.md) / [zig-workers.md](zig-workers.md#2-c-sources-and-cimport); external `--pkg-dir`/`--system`/`--fork` roots; local-only system libs; computed embeds stay local).

## Checks

Seed determinism, failing tests for wrong coverage counts or stale cache entries, and safe parallel runs of two checkers.

## Measurement

Sizes 8, 64, 256 comparing cold plain, warm plain, warm Gust, and worker Gust on time, CPU, memory, I/O, and coverage.

## Out of scope

Incremental compilation, `--watch`, build web UI.

## Open questions

- Which public projects support both Zig 0.16 and 0.17 when step 7 starts?
- Exact plain-Zig byte determinism per target (answered in step 2).
