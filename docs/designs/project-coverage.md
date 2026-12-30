---
kind: design
topic: larger Zig projects
audience: contributors
status: planned
---

# Prove Gust on real Zig projects

## Goal

Know exactly which parts of a real Zig project Gust speeds up, which it returns to Zig, and why. Then support the most valuable missing cases.

## Current behavior

The checks use a [small example](../../examples/zig/build.zig) with four independent programs. Real projects have shared modules, generated code, libraries, C sources, packages and many steps.

Gust returns anything it cannot verify to Zig. The result stays correct, but the build gains nothing. No test would notice if a change made more actions fall back.

## Design

### Generated project

A Go program in `scripts/projectcheck` writes a complete project into an empty directory. The same seed and size always produce the same files.

| Part | Purpose |
| --- | --- |
| A shared module used by every program | One edit affects many actions |
| A chain of modules five levels deep | Finding inputs through several imports |
| A tool that generates a source file | A build step that depends on a compiled program |
| Build options | A generated module with changing content |
| One static and one shared library with consumers | Linking against project outputs |
| Unit tests, with one that fails on request | Exit status and test output |
| Embedded text and binary files | Inputs that are not Zig code |
| A local package and a fetched one | Dependencies through `build.zig.zon`. Fetched packages unpack into `zig-pkg` and [already work](zig-workers.md#current-behavior) |
| An edited file inside `zig-pkg` | Zig allows this, so it has to cause a new compilation |
| One C source file | An action Gust cannot cache today |
| One system library | An action Gust cannot cache today |
| Names with spaces and non-ASCII letters | Path handling |

The size option sets the number of programs. The normal check uses 8, and measurements also use 64 and 256.

### Expected coverage

The checker contains the expected number of `hit`, `local`, `remote` and `pass` events for each phase, along with the reason for each `pass`. A change that improves or reduces coverage has to update this table in the same commit.

### Phases

| Phase | Expected result |
| --- | --- |
| Plain Zig build | Reference outputs |
| First Gust build | Same outputs, no hits |
| Repeat after deleting `.zig-cache` and `zig-out` | Every eligible action is a hit |
| Edit the shared module | Exactly the dependent actions compile |
| Edit the generator's input | The generator is a hit, and its consumers compile |
| Change a build option | Only its users compile |
| Edit `build.zig` without changing the graph | All actions are hits |
| Add and remove a module | Only the affected actions compile |
| Delete one installed file | It is restored without compiling |
| Failing test | Same output and exit status as Zig |
| Syntax error | Same message and exit status as Zig |

Each phase runs with 1 and 16 jobs on both supported Zig versions. The distributed run uses the simulated workers. A separate opt-in run uses enrolled ones.

### Targets

Build for Linux, macOS, Windows and WebAssembly. Inspect foreign files with Go's standard readers for ELF, Mach-O and PE. Check the WebAssembly header directly. Never run a foreign program.

### Comparing outputs

Compare installed files byte for byte. Zig can embed paths or identifiers that differ between two plain builds. Build twice with plain Zig first, at the same absolute path, and exclude only the differences that this reveals. Debug information contains absolute paths, so test a different directory separately. Compare the remaining sections, symbols and program behavior for those files.

## Settings

None for users. The checker accepts `--size`, `--seed`, `--jobs`, `--live`, `--gust` and `--keep`, which preserves the generated project after a failure.

## Failure handling

The checker stops at the first unexpected result. It prints the phase, the seed, the unexpected events and the command to reproduce it. It runs inside the [headless limits](../cookbook/headless.md#resource-limits) and removes only its own directory.

## Implementation steps

1. Write the generator and its determinism test.
2. Add the comparison of plain and Gust builds with local compilation only.
3. Add the coverage table and all edit phases.
4. Add job counts, the second Zig version and foreign targets.
5. Add simulated and live workers.
6. Add `make projectcheck`, and include it in the release rehearsal.
7. Try a few public Zig projects by hand. Record pass-through reasons by lost time in a report.
8. Support the most expensive reason, then repeat.

## Likely next cases

| Reason today | What support needs |
| --- | --- |
| C sources and `@cImport` | The input discovery from the [C and C++ design](cpp-workers.md), as planned for [Zig workers](zig-workers.md#2-c-sources-and-cimport) |
| Packages outside the project, through `--pkg-dir`, `--system` or `--fork` | Treat the directory as another input root and hash the files that are read. Its name proves nothing about its content |
| System libraries | The library file and its headers as inputs, on the local cache only |
| Computed embed paths | Probably never. The compiler could report the file only after reading it |

## Checks

- The same seed gives identical projects, and different seeds differ.
- A deliberately wrong coverage number fails the check.
- A deliberately stale cache entry fails the check.
- Two checkers can run at the same time.

## Measurement

Use sizes 8, 64 and 256. Compare plain Zig with an empty cache, plain Zig with its cache, Gust with a hit, and Gust with workers. Report time, CPU, memory, I/O and coverage.

## Out of scope

Incremental compilation, `--watch` and the build system's web interface stay with Zig.

## Open questions

- Which public projects support both Zig 0.16 and 0.17? Pick them when step 7 starts, because this changes quickly.
- Are Zig's outputs identical across two plain builds for each target? Step 2 answers this.
