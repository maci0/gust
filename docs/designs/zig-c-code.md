---
kind: design
topic: Zig programs with C code and system libraries
audience: contributors
status: in progress
---

# Cache Zig programs that use C

## Goal

`gust zig build` reuses the result of a Zig program that compiles C or C++ files, links the C library or links system libraries. A change to any file it depends on, including a header that did not exist before, causes a new compilation.

## Current behavior

One C file, or just `link_libc`, sends the whole compilation back to Zig. The result is correct, but a fresh checkout compiles everything again.

## Design

### Two steps to a result

Gust knows the inputs of pure Zig code before compiling. For C code, it learns them [from the compiler](../research/zig-c-inputs.md) afterwards. A result is therefore found in two steps.

1. **The request.** A key covers the arguments, the Zig sources, the project's location, the complete Zig library, the native system and processor, and the C compiler that Zig asks for the location of the C library. It finds the notes of earlier compilations.
2. **The notes.** Each lists what one compilation depended on: files with the hash of their content, and paths where nothing existed. If every line is still true, the stored result is used.

Gust keeps the notes of the last eight different results, so switching between branches stays fast.

### What the notes contain

| Kind | Source |
| --- | --- |
| C sources and headers | The compiler's report |
| Objects and libraries named in the arguments | The arguments |
| System libraries and start files | The linker's output, including files named inside linker scripts |
| Places where a header was not found | Every name in quotes or angle brackets on a preprocessor line of every file read, tried in every search directory. This includes names that reach `__has_include` through a macro |
| Places where a library was not found | Each library name in every library directory |

The last two are a superset of what the compiler tried. A file that appears in an irrelevant place costs one compilation, never a wrong result.

### What stays with Zig

- Sources that use `__DATE__`, `__TIME__`, `__TIMESTAMP__` or the assembler's `.incbin` and `.include`
- `__has_include` with a macro instead of a name, in files outside the system's header directories
- Compiler options outside a list of known ones, such as `-include` and plugins
- Clients other than Linux, and environment variables that change the C toolchain, except `CC`

These are compiled once by Gust or Zig, as before, and their result is not stored.

### Local only

These compilations run on the client. System headers and libraries never travel to a worker, and a worker's versions could differ. Compilations for an explicit target use only files that come with Zig, so workers can take them [in a later step](zig-workers.md#2-c-sources-and-cimport).

## Settings

None. `--no-cache` skips the cache as usual.

## Failure handling

| Event | Result |
| --- | --- |
| A file changes during the compilation, or changed less than 0.1 seconds before it | The result is used but not stored |
| Zig had the result in its own cache | The result is used but not stored, because the linker says nothing |
| The notes are damaged or incomplete | The program is compiled again |
| The compiler prints a warning | Zig handles the original command, so the message appears as usual |

## Implementation steps

1. Accept C arguments and build the request key.
2. Collect and check notes.
3. Store and restore results, with trace events and reasons.
4. Extend the documentation and the checks.

## Checks

- Edit, add, delete and shadow a project header. Do the same with a file that is only tested with `__has_include`.
- Change a static library, a system library, the C compiler and each option.
- Compare every file the compiler opens under `strace` with the notes. A file that is missing in the notes fails the check.
- Compare the output with plain Zig, and run it.
- Run everything with both Zig versions, C and C++, Debug and release modes, native and explicit targets.

## Measurement

Compare plain Zig and Gust for a project with C code in a fresh checkout, and for a build where nothing changed.

## Out of scope

`zig cc` as a compiler for other build systems, `translate-c` steps and Objective-C.
