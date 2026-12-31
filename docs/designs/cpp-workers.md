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

Expand `@file` arguments first, including nested ones. Decide on the full command.

These stay on the existing route: preprocessing or assembly only, several sources, standard input, precompiled headers, modules, plugins, profile data, coverage, split debug files, save-temps, an unresolved `-march=native` or `-mtune=native`, assembler with `.include` or `.incbin`, and any unknown option.

### Finding inputs

The [research](../research/cpp-and-linkers.md#finding-what-a-compilation-reads) shows that compiler dependency output is not complete on its own.

1. Run the local compiler with `-M` and the original options, without `-o`, `-MD`, `-MMD`, `-MF` and similar output options. Leaving those in can overwrite the object file. The result lists each header and `#embed` file that was read.
2. Ask the compiler for its search directories, including `--embed-dir`.
3. For each `#include`, `#include_next`, `__has_include` and `__has_embed`, record every earlier place where the file was **not** found. With GCC, also record the missing `header.gch` beside each candidate. A file created in one of these places later must cause a miss.
4. If a header exists but was only tested with `__has_include`, add it. GCC leaves it out of its list.
5. Hash every input. System headers count as inputs too.

Do not cache a compilation if an input's modification or change time is at or after the moment Gust started looking. An edit in that window could go unnoticed.

Remember the list per source and option set. If no input and no missing path has changed, the next build skips step 1.

### Environment

These variables are part of the key: `CPATH`, `C_INCLUDE_PATH`, `CPLUS_INCLUDE_PATH`, `GCC_EXEC_PREFIX`, `COMPILER_PATH`, `SOURCE_DATE_EPOCH`, `LANG` and `LC_*`. Send them to the worker as well. `DEPENDENCIES_OUTPUT` and `SUNPRO_DEPENDENCIES` add outputs, so a command that has them set is not eligible.

`__DATE__`, `__TIME__` and `__TIMESTAMP__` make a result depend on the clock. A source or header that contains one is not cached.

### Compiler identity

Hash all of these:

- the driver, and the programs it reports through `-print-prog-name`, resolved through `PATH` when only a name is returned
- the shared libraries those programs load, such as `libLLVM`
- its built-in headers, version output and target
- GCC's specs, and Clang's automatically loaded configuration files

Resolve `-march=native` and `-mtune=native` with `-###`. Keep everything the compiler adds, including GCC's cache size parameters and Clang's feature list.

### Compiler on the worker

1. **Zig's C compiler first.** Workers already have a verified Zig, so `zig cc` and `zig c++` need no further installation. This covers projects that use Zig as their C compiler.
2. **GCC and Clang** next. The worker needs the same compiler identity. Report a mismatch in `gust workers check`. Do not install system packages on a worker.

### Running a job

Recreate the inputs under a private root that mirrors their absolute paths. Run the compiler in its own mount namespace with that root, so it sees exactly the client's paths. icecream and sccache-dist work the same way.

If a worker does not allow namespaces, use `-ffile-prefix-map`. It corrects debug information, `__FILE__` and assertions. Warnings still show the worker's path, so Gust has to discard a result that produced any and compile locally.

Pass only the environment variables in the key. Disable network access where the system allows it.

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

The first milestone targets GCC on Linux x86-64. CMake stores Gust's usual launcher, which forwards to the isolated compiler when a Gust build supplies that route. An enrolled build uses the native route for eligible invocations by default. Explicit launchers still take precedence. The worker runs the original dependency flags and returns GCC's depfile bytes alongside the object.

The milestone scans dependencies for each invocation. It accepts a restricted set of options and literal includes while discovery persistence and conditional include checks are developed. Compiler errors and diagnostics from the sandbox trigger the original local compile. The first live check compares CMake/Ninja objects and depfiles at the same paths. Later checks exercise difficult projects, with links and other local steps measured separately.

The second milestone runs Arch's installed `makepkg` with its original arguments and terminal. A build-scoped coordinator serves the compiler aliases, CMake launchers and Cargo wrapper inherited by the package's plain build tools. Test what survives `makepkg` configuration. An enabled ccache or distcc backend takes precedence, and fakeroot compilation and configure probes stay local. Resolve tuning options against the client compiler and account for LTO code generation in the local link. Compare file contents from small package fixtures with plain `makepkg`.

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
- Add and delete a file that is only tested with `__has_include`, and add a `.gch` file beside a header.
- Edit a header immediately before and during the compilation.
- Change each environment variable in the key.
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
- Do GCC and Clang produce identical C++ objects when only the working directory differs, given prefix mapping? One C file did in a local test.
- Does `zig cc` report dependencies and map paths as completely as Clang?
