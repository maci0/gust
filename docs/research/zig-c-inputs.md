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
