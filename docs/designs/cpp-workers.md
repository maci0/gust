---
kind: design
topic: native C and C++ workers
audience: contributors
status: planned
---

# Compile C and C++ on Gust workers

## Problem

C and C++ can already use [distcc over Sortie](../cookbook/distcc.md), but that needs matching compilers installed on every worker, opens a session for each miss and sends preprocessed source. [Preprocessing can change the program or hide an error](../reports/cpp-preprocessing.md).

## Design

Reuse the Zig worker's protocol, cache and session handling. Add an adapter for compiler commands.

1. **Eligibility.** Accept one source file compiled with `-c` to one object file, using options from a list of known ones. Everything else takes today's route.
2. **Find inputs.** Run the local compiler with `-M` to list every header. Record the search directories as well, because a new file placed earlier in the search path changes the result.
3. **Send original files.** Recreate their paths below a private root on the worker. Use the compiler's prefix mapping so paths in debug information match a local build.
4. **Identify the compiler.** Hash the driver, the programs it starts, its built-in headers and its reported target. System headers count as inputs.
5. **Provide the compiler.** Start with `zig cc` and `zig c++`, because workers already have a verified Zig. Support GCC and Clang when the worker's compiler has the same identity.
6. **Return** the object, dependency file, diagnostics and exit status. A failed compilation is never cached. Its error comes from the local compiler.

## Stay local

Precompiled headers, modules, plugins, profile data, coverage, `-march=native` without a resolved CPU, assembler with includes, response files that cannot be expanded, several sources in one command, and any unknown option.

## Checks

Compare code, symbols and debug information with a local build for C and C++, native and cross targets. Cover edited, added, removed and shadowed headers, `__FILE__`, `__DATE__`, warnings, errors, dependency files, paths with spaces, a lost worker and a source changed during the build.

## Order

Local caching with the new input discovery first, then remote execution of the same actions. That proves the cache key before the network is involved.
