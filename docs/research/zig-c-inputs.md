---
kind: research
topic: what a Zig compilation with C code reads
audience: contributors
date: 2026-12-31
---

# What Zig reads when a project contains C code

Tested 2026-12-31 on Linux x86-64 with Zig 0.17.1 and 0.16.0 via `strace`, compiler protocol replies, and stdlib source:

| Finding | Evidence |
| --- | --- |
| Zig reports all read C sources and project/system headers in its standard input list | 2-file C test (`stdio.h`, `math.h`) |
| Zig omits linked system libs and startfiles (`libc.so.6`, `crt1.o`) from that list | `strace` vs protocol reply |
| `--verbose-link` prints exact linked libs/startfiles (Zig linker + LLD), **except** on Zig-cache hits | `strace` in Debug & ReleaseFast, 2nd run |
| Native builds use system headers/libs (fixed list in `std/zig/system/NativePaths.zig`) and query `CC` via `PATH` (`LibCInstallation.zig`); explicit targets use Zig's bundled libc | Protocol paths + stdlib |
| `/usr/lib/libc.so` is a linker script naming further libraries | File inspection |
| Zig 0.17 removed `@cImport`; Zig 0.16 Debug fails linking very new glibc (`R_X86_64_PC64`) | Compiler errors |

## Implications

- Use Zig's input report directly (no `-M` pre-pass needed), plus negative search paths so newly added shadowing headers invalidate.
- Never rewrite native C builds to explicit targets (switches headers/libc).
- Read linked libs from `--verbose-link` and skip caching on Zig-cache hits.

## Not verified

macOS clients, non-`/usr` distros (e.g., NixOS), and whether Zig reports `#embed`/`.incbin` reads (Gust guards both independently).

## Portable object experiment

Checked 2027-01-01 with Zig 0.17.1 and 0.16.0. Both compilers emitted DWARF for a C file passed with `-Mroot -fstrip`. Reversing those two flags removed the debug sections. Zig's `build-obj --help` explains that per-module options reset after each `-M`. In a second probe Zig 0.16.0 emitted different bytes for absolute and relative C source names when compiling signed addition with default debug mode and `-fstrip`. The three explicit release modes produced matching bytes in that probe. Keep debug builds and ambiguous flag orders local.

Checked 2027-01-01. [GCC's search rules](https://gcc.gnu.org/onlinedocs/cpp/Search-Path.html) describe the including file's directory as the first candidate for a quoted include. [Clang's header queries](https://clang.llvm.org/docs/LanguageExtensions.html#has-include) can also observe absent files. A conservative worker can take only literal quotes that already resolve at that first candidate, with no additional search directories or existence queries.

Tested both installed compilers with `zig build-obj` and a stripped `aarch64-linux-musl` object. A sibling header and `<stdint.h>` appeared in the protocol input list. Zig 0.17.1 used absolute working-directory paths for the project files and Zig 0.16.0 used relative paths. Both identified the bundled header relative to the Zig library. [Maker's input handler](https://codeberg.org/ziglang/zig/src/tag/0.17.1/lib/compiler/Maker/Step.zig) accepts paths relative to the working directory. In a generated build graph Zig 0.16.0 passed an absolute C filename, so portable commands must exclude path-sensitive macros before converting that argument.
