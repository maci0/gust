---
kind: design
topic: faster C, C++ and Rust linking
audience: contributors
status: planned
---

# Link faster without surprising anyone

## Problem

After an edit, most of a warm build can be one link step. Compiler caches do not help, because the inputs changed. The default GNU linker is mostly single-threaded. LLD, mold and Wild use several cores.

## Design

1. **Opt in.** A setting such as `GUST_LINKER=auto` selects the fastest compatible linker that is installed. Gust never changes the linker by default.
2. **Respect the project.** An existing `-fuse-ld`, `-B`, linker script, linker plugin or Cargo linker setting wins.
3. **Only native Linux ELF links at first.** Cross links, macOS, Windows and link-time optimization keep the project's linker until each is verified.
4. **Pass the option through the driver.** The existing [shim](../architecture/build.md#one-shim-for-several-compilers) adds `-fuse-ld=` only to commands that link. The compiler driver keeps control of system libraries.
5. **Show the choice.** The trace names the linker and the reason it was or was not used.

If the chosen linker fails, run the original command once. Show the original error if that fails too. Report the fallback, because a silent retry would hide an incompatibility.

## Checks

Run the resulting programs. Compare exported symbols, needed libraries, run paths, build IDs, exceptions across libraries, thread-local storage, constructors, static archives, version scripts and debug information. Test missing symbols and a missing linker.

## Measurement

Link a small, a medium and a large program with each installed linker. Report time, CPU and peak memory. A faster linker that needs far more memory is not automatically better.
