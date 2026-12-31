---
kind: research
topic: what a Zig compilation with C code reads
audience: contributors
date: 2026-12-31
---

# What Zig reads when a project contains C code

**Question:** which files must a cache key cover when a Zig program compiles C sources, links the C library or links system libraries?

Everything here was tested on Linux x86-64 with Zig 0.17.1 and 0.16.0, by running the compiler under `strace` and reading its protocol replies. Zig's own library source is part of each release.

## Findings

| Fact | How it was checked |
| --- | --- |
| Zig reports every C source and header it read, from the project and from the system, in the same list as Zig files | A program with two C files that include project headers, `stdio.h` and `math.h` |
| It does **not** report the system libraries and start files it links | The same reply has no `libc.so.6` or `crt1.o`, but the trace opens them |
| `--verbose-link` prints exactly those files, for Zig's own linker and for LLD | Compared with the trace in Debug and ReleaseFast |
| `--verbose-link` prints nothing if Zig had the result in its own cache | Second run |
| A native build uses the system's C headers and libraries. An explicit target uses the ones that come with Zig | Paths in the reply |
| For a native build, Zig runs `cc` to find the C library. `CC` and `PATH` decide which one | Trace, and `std/zig/LibCInstallation.zig` |
| Header and library directories of a native build are a fixed list | `std/zig/system/NativePaths.zig`, identical in both versions |
| `/usr/lib/libc.so` is a text file that names further libraries | Its content |
| Zig 0.17 no longer has `@cImport` | `error: invalid builtin function` |
| Zig 0.16 cannot link the C library of a very new Linux distribution in Debug mode, with or without Gust | `unhandled relocation type R_X86_64_PC64` |

## What follows for Gust

- The compiler's report is the right source for headers. Running it with `-M` first is unnecessary.
- The report only names files that exist. A header that appears later in a directory searched earlier would change the result, so Gust has to remember **where nothing was found**.
- An explicit target cannot replace a native one here, as it does for pure Zig code. It would switch to different headers and libraries.
- Libraries have to come from the linker's output, and a result that Zig took from its own cache cannot be recorded.

## Not verified

- Clients on macOS, and Linux distributions that keep their files outside `/usr`, such as NixOS.
- Whether Zig reports files read through `#embed` or the assembler's `.incbin`. Gust handles both without relying on it.
