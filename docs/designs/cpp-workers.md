---
kind: design
topic: native C and C++ workers
audience: contributors
status: planned
---

# Compile C and C++ on Gust workers

## Goal

`gust make`, `gust cmake --build` and `gust ninja` should use the enrolled Sortie machines without distcc, with the same trust and caching rules as Zig.

## Current behavior

The [shim](../architecture/build.md#one-shim-for-several-compilers) passes C and C++ calls to an installed ccache, distcc or sccache. [distcc over Sortie](../cookbook/distcc.md) works, but it needs matching compilers and distccd on every worker, opens a session for each miss and sends preprocessed source. [Preprocessing can change the program or hide an error](../reports/cpp-preprocessing.md).

## Design

Reuse the Zig worker's connection, cache and safety checks. Add an adapter that understands C compiler commands.

### Eligible commands

Accept a command that compiles one C or C++ file to one object with `-c`. Every option must be on a list of known options, grouped by effect:

| Group | Examples | Treatment |
| --- | --- | --- |
| Code generation | `-O2`, `-g`, `-fPIC`, `-std=` | Part of the key, passed on unchanged |
| Input paths | `-I`, `-isystem`, `-iquote`, `-include` | Part of the key, rewritten for the worker |
| Definitions | `-D`, `-U` | Part of the key |
| Dependency files | `-MD`, `-MMD`, `-MF`, `-MT`, `-MQ` | Created on the client from the known inputs |
| Diagnostics | `-W…`, `-fdiagnostics-color` | Part of the key, because the messages are replayed |

These stay on the existing route: preprocessing or assembly only, several sources, standard input, precompiled headers, modules, plugins, profile data, coverage, split debug files, save-temps, an unresolved `-march=native`, assembler with `.include` or `.incbin`, `#embed` until it is supported, and any unknown option.

### Finding inputs

1. Run the local compiler with `-M` and the original options. It lists each header that was read.
2. Ask the compiler for its search directories.
3. For each `#include`, record the earlier directories where the header was **not** found. A file created there later must cause a miss.
4. Hash every input. System headers count as inputs too.

Remember the header list per source and option set. If no input or missing path has changed, the next build skips step 1.

`__DATE__`, `__TIME__` and `__TIMESTAMP__` make a result depend on the clock. A source or header that contains one is not cached.

### Compiler identity

Hash the driver, the programs it reports through `-print-prog-name`, its specs, its built-in headers, its version output and its target. Resolve `-march=native` to explicit options before hashing.

### Compiler on the worker

1. **Zig's C compiler first.** Workers already have a verified Zig, so `zig cc` and `zig c++` need no further installation. This covers projects that use Zig as their C compiler.
2. **GCC and Clang** next. The worker needs the same compiler identity. Report a mismatch in `gust workers check`. Do not install system packages on a worker.

### Running a job

Recreate the inputs under a private root that mirrors their absolute paths. Use prefix mapping options so debug information, `__FILE__` and assertions contain the client's paths. Run the compiler with a minimal environment and without network access where the system allows it.

Return the object, diagnostics and exit status. Cache successful results only. If the worker reports a compiler error, run the original command locally and show that result.

## Settings

| Setting | Effect |
| --- | --- |
| `GUST_CC=auto` | Use the native route for eligible commands, then the existing wrappers |
| `GUST_CC=wrappers` | Use only ccache, distcc and sccache, as today |

The first release keeps `wrappers` as the default. The trace shows the route and the reason for each ineligible command.

An explicitly configured ccache, sccache or distcc always wins.

## Failure handling

| Event | Result |
| --- | --- |
| The option parser is unsure | The existing route handles the command |
| A header changes during the job | The result is discarded and the original command runs |
| The worker's compiler differs | That worker is skipped for C and C++, and still serves Zig |
| The worker is lost | The [scheduler](scheduling.md) returns the action to the queue |
| The object differs from a local build in a test | The option or construct involved becomes ineligible |

## Implementation steps

1. Write the option parser, with a table of options and tests. It changes nothing yet.
2. Add input discovery and action keys. Log what would have been a hit and compare it with ccache.
3. Add the local cache behind `GUST_CC=auto`.
4. Add worker execution with Zig's C compiler.
5. Add matching GCC and Clang.
6. Compare with ccache and distcc on real projects, then decide on the default.

Local caching comes before remote execution. It proves the key while the network is still out of the picture.

## Checks

- Compare machine code, symbols, relocations and debug information with a local build, for C and C++, `x86_64` and `aarch64`, with and without optimization.
- Edit, add, delete and shadow a header. Cover system headers and a header reached through a symlink.
- Check `__FILE__`, `assert`, `__COUNTER__`, `__has_include`, line directives and macros that depend on the include path.
- Compare warnings, errors, colors and exit codes byte for byte.
- Check dependency files with Make and Ninja, including paths with spaces, `$` and `#`.
- Lose a worker at every stage of a job.
- Run the [existing wrapper tests](../cookbook/traditional.md#verify-the-integration) unchanged with `GUST_CC=wrappers`.

## Measurement

Build at least two public projects, one in C and one in C++. Compare plain, ccache, distcc over Sortie and Gust on a clean build, a full hit and an edited header. Report time, client CPU and transferred bytes.

## Out of scope

Distributed linking, Windows compilers, Objective-C, CUDA and C++ modules.

## Open questions

- Is running `-M` cheap enough, or should Gust scan includes itself? Measure on the larger project.
- Do GCC and Clang produce identical objects when only the working directory differs, given prefix mapping? Step 2 answers this.
