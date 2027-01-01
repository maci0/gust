---
kind: design
topic: Zig programs with C code and system libraries
audience: contributors
status: in progress
---

# Cache Zig programs that use C

## Goal

Cache `gust zig build` targets that compile C/C++ files or link libc/system libraries, invalidating on any input change including newly added shadowing headers.

## Current behavior

Any C file or `link_libc` previously passed through to Zig, recompiling on every clean checkout.

## Design

### Two-step lookup

Because C inputs are discovered [from the compiler after compilation](../research/zig-c-inputs.md), lookup uses two stages (retaining up to 8 note entries per request key for fast branch switching):

1. **Request key:** args, Zig sources, project path, full Zig library, native system/CPU, and the `CC` Zig queries for libc.
2. **Notes:** `(path, sha256)` for every read file plus negative paths where nothing existed; a hit requires all hashes and absences to hold.

Notes capture: C sources/headers (compiler report), CLI objects/libs, linker-reported system libs/startfiles (including linker-script refs), negative header search paths (every `#include`/`__has_include` name across all search dirs, including macro-expanded names), and negative library search paths (conservative superset—false misses only, never stale hits).

### What stays with Zig

Uncached (compiled locally without storing): `__DATE__`/`__TIME__`/`__TIMESTAMP__`, `.incbin`/`.include`, macro `__has_include` outside system headers, unknown compiler flags (e.g., `-include`, plugins), non-Linux clients, and C-toolchain env vars other than `CC`.

### Client and worker boundary

Host headers and libraries stay on the client. [Selected explicit-target C objects](zig-workers.md#first-worker-route-for-zig-c-objects) use a complete portable input manifest instead of the two-step client lookup.

## Settings

None (`--no-cache` bypasses as usual).

## Failure handling

Files modified during or <0.1 s before compile, Zig-cache hits (silent linker), or compiler warnings run/use results without caching; corrupt notes recompile.

## Implementation steps

1. Accept C args and build request key.
2. Collect and validate notes.
3. Store/restore results with trace events/reasons.
4. Add docs and checks.

## Checks

Edit/add/delete/shadow project and `__has_include` headers; mutate static/system libs, `CC`, and flags; verify `strace`-opened files ⊆ notes; compare output/execution against plain Zig across both Zig versions, C/C++, debug/release, and native/explicit targets.

## Measurement

Compare plain Zig vs Gust on clean-checkout and warm C-containing Zig builds.

## Out of scope

Standalone `zig cc` for other build systems, `translate-c`, Objective-C.
