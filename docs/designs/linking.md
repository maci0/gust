---
kind: design
topic: faster C, C++ and Rust linking
audience: contributors
status: in progress
---

# Link faster without surprising anyone

## Goal

Opt-in faster linking after edits without altering program behavior.

## Current behavior

By default Gust leaves linking untouched. After edits, link inputs change and GNU `ld` can dominate C/C++ builds. `lld`, `mold`, and `wild` parallelize across cores (**Rust 1.90+ on x86-64 Linux already defaults to LLD**, so benchmark against LLD; see [cpp-and-linkers.md](../research/cpp-and-linkers.md#linkers)).

## Design

### Choosing and validating a linker

Inactive unless `GUST_LINKER` is set. `auto` selects the first installed linker passing a memoized C + C++ link-and-run smoke test with the project compiler (initial preference `mold` → `lld` → `wild`, finalized by [measurements](#measurement)).

Use the [driver's own selection mechanism](../research/cpp-and-linkers.md#native-link-selection). Check host ELF architecture and native target before running generated code. Link isolated, header-free inputs with `-Wl,-v`, require the requested linker banner and native ELF, then run only those probes. Memoize successful checks under Gust's cache by compiler, linker, search environment and probe version. Never cache a project's link output or test result.

### Local diagnosis

With the default policy, `gust doctor` does no linker work. When requested through `GUST_LINKER`, check the setting and run the same [native driver probes](../research/cpp-and-linkers.md#native-link-selection) against installed GCC and Clang drivers on PATH. Give all checks a shared time budget. Ignore saved successes and leave the probe cache unchanged, so a broken installation is visible even after a successful build. Show which drivers passed. A named linker that fails with all available drivers needs a fix. When `auto` finds no candidate the default is still usable.

### Eligible links

Native Linux ELF program/shared-lib links via GCC or Clang (link-only or compile+link) with: no `-fuse-ld`, `--ld-path`, `-B`, `-T`, `-Wl,-T`, `-specs`, `-r`, `-static-pie`, or linker plugin flags (after `@file` expansion); no linker-script inputs; no LTO; no linker env vars.

Exception: recognize `rustc`'s own default `-fuse-ld=lld` / bundled `-B` so a second `-Clink-arg=-fuse-ld=…` detects user choice. Cross, macOS, Windows, and `zig build` links keep their original linker.

### Applying the choice

Keep the [Zig shim](../../internal/shim/delegate.zig) and fallback launchers as forwarders. Only when enabled, supply a Go launcher in front of automatic C wrappers. It passes compiles and unsupported calls to the existing route and appends one flag to eligible local driver links. Make and Ninja use the existing temporary aliases. CMake 3.21+ receives the stable launcher through `CMAKE_C_LINKER_LAUNCHER` and `CMAKE_CXX_LINKER_LAUNCHER` on first configure. Existing choices win. Outside Gust the launcher executes the original command.

| Compiler | LLD | mold | Wild |
| --- | --- | --- | --- |
| GCC | `-fuse-ld=lld` (≥9) | `-fuse-ld=mold` (≥12) | `-fuse-ld=wild` (≥16) |
| Clang | `--ld-path=<abs>` | `--ld-path=<abs>` | `--ld-path=<abs>` |

Older GCC or `ARG_MAX` overflow keeps original command. For Cargo, inject via the shim's `cc` entry point (avoiding `rustc` fingerprint invalidation; changing `GUST_LINKER` takes effect on next link; custom Cargo linkers left alone). Limit concurrent accelerated links under low RAM (`mold`/`wild` spawn up to 32 threads).

## Settings

`GUST_LINKER`: unset/`default` (project linker), `auto` (first tested), or `mold`/`lld`/`wild` (fail clearly if missing or failing probe). Traces log linker choice/reason; `gust doctor` lists installed linkers and probe status.

## Failure handling

Hold the first attempt's diagnostics until it succeeds. On accelerated link failure (unless cancelled), retry once with the original command and its original streams, overwriting partial outputs. Exclude stdin input and other commands unsafe to run twice.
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

Interleaved small/medium/large links with and without debug info, reporting wall time, CPU, and peak RSS (`auto` may prefer lower-memory linkers on constrained hosts).

## Out of scope

Incremental/remote linking, LTO, macOS/Windows linkers.

## Open questions

- Do GDB and `perf` accept debug info from each linker?
- Should fallback warnings print every build or once per project/day?
