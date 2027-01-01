---
kind: design
topic: faster C, C++ and Rust linking
audience: contributors
status: planned
---

# Link faster without surprising anyone

## Goal

Opt-in faster linking after edits without altering program behavior.

## Current behavior

Gust leaves linking untouched; after edits, link inputs change and single-threaded GNU `ld` can dominate C/C++ builds. `lld`, `mold`, and `wild` parallelize across cores (**Rust 1.90+ on x86-64 Linux already defaults to LLD**, so benchmark against LLD; see [cpp-and-linkers.md](../research/cpp-and-linkers.md#linkers)).

## Design

### Choosing and validating a linker

Inactive unless `GUST_LINKER` is set. `auto` selects the first installed linker passing a memoized C + C++ link-and-run smoke test with the project compiler (initial preference `mold` → `lld` → `wild`, finalized by [measurements](#measurement)).

### Eligible links

Native Linux ELF program/shared-lib links via GCC or Clang (link-only or compile+link) with: no `-fuse-ld`, `--ld-path`, `-B`, `-T`, `-Wl,-T`, `-specs`, `-r`, `-static-pie`, or linker plugin flags (after `@file` expansion); no linker-script inputs; no LTO; no linker env vars.

Exception: recognize `rustc`'s own default `-fuse-ld=lld` / bundled `-B` so a second `-Clink-arg=-fuse-ld=…` detects user choice. Cross, macOS, Windows, and `zig build` links keep their original linker.

### Applying the choice

[delegate.zig](../../internal/shim/delegate.zig) appends one flag (even when routed via `ccache`):

| Compiler | LLD | mold | Wild |
| --- | --- | --- | --- |
| GCC | `-fuse-ld=lld` (≥9) | `-fuse-ld=mold` (≥12) | `-fuse-ld=wild` (≥16) |
| Clang | `--ld-path=<abs>` | `--ld-path=<abs>` | `--ld-path=<abs>` |

Older GCC or `ARG_MAX` overflow keeps original command. For Cargo, inject via the shim's `cc` entry point (avoiding `rustc` fingerprint invalidation; changing `GUST_LINKER` takes effect on next link; custom Cargo linkers left alone). Limit concurrent accelerated links under low RAM (`mold`/`wild` spawn up to 32 threads).

## Settings

`GUST_LINKER`: unset/`default` (project linker), `auto` (first tested), or `mold`/`lld`/`wild` (fail clearly if missing or failing probe). Traces log linker choice/reason; `gust doctor` lists installed linkers and probe status.

## Failure handling

On accelerated link failure (unless cancelled), retry once with the original command (overwriting partial outputs):
- Retry succeeds → emit warning naming linker/program even without `--trace` (for Rust, write warning to trace only since `rustc` parses linker stderr and emits extra output as warnings in ≥1.97).
- Retry fails → return original linker error verbatim.

## Implementation steps

1. Build benchmark fixture and measure direct linker runs.
2. Add shim link detection + trace only.
3. Add explicit `GUST_LINKER` for C/C++.
4. Add `auto`, probe cache, and `gust doctor` checks.
5. Add Rust support.
6. Document results and exclusions.

## Checks

Compare default vs each linker across output/exit status, exported/undefined/versioned/visible symbols, `DT_NEEDED`/`RUNPATH`/`SONAME`/interpreter, build-ID, stack perms, RELRO, and PIE on fixtures covering C++ exceptions across `.so`, TLS, ctors/dtors, weak symbols, duplicate archive members, `--whole-archive`, `--as-needed`, version scripts, large debug info, and Rust+C. Also test missing symbol/lib, crashing linker, unknown flag, `@file`, and cancellation.

## Measurement

### Native driver comparison

Generate a C shared library, a C++ shared library and a position-independent C++ executable. Exercise thread-local data, constructor and destructor ordering, a weak function, exceptions across the library boundary, and two archive members with the same basename. Compare the [ELF contracts](../research/cpp-and-linkers.md#comparing-linked-elf-programs) against the driver's default. Require the expected linker banner and the Gust selection event on instrumented runs. Never execute an object for a different host.

Compile the input objects once. Rotate link order and record median wall and CPU times, peak RSS and output size for each object count. Report failures separately. The setup cost of compiling inputs does not belong in the link timings.

Interleaved small/medium/large links with and without debug info, reporting wall time, CPU, and peak RSS (`auto` may prefer lower-memory linkers on constrained hosts).

## Out of scope

Incremental/remote linking, LTO, macOS/Windows linkers.

## Open questions

- Do GDB and `perf` accept debug info from each linker?
- Should fallback warnings print every build or once per project/day?
