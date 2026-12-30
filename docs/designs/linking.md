---
kind: design
topic: faster C, C++ and Rust linking
audience: contributors
status: planned
---

# Link faster without surprising anyone

## Goal

Shorten the link step after a small edit, when the user asks for it, without changing how the resulting program behaves.

## Current behavior

Gust never touches linking. Compile calls can go to a cache, while link calls always run the project's own command. After an edit, the link inputs have changed, so no cache can help. In a large project, one link can then take longer than everything else.

LLD, mold and Wild can use several CPU cores. Many systems still default to GNU ld, which does most of its work on one.

## Design

### Choosing a linker

Gust does nothing unless `GUST_LINKER` is set. With `auto`, it uses the first linker in this order that is installed and passes its test:

1. mold
2. LLD
3. Wild

The order is a starting point. The [measurement](#measurement) decides the final one.

The test links and runs a small C program and a small C++ program with the project's own compiler. The result is remembered for the identity of the compiler and linker. This catches a compiler that does not accept the linker's name and a missing runtime library.

### Eligible links

A command is eligible when all of these are true:

- a GCC or Clang driver links a native Linux ELF program or shared library
- the command compiles nothing, or its sources come with a link step in the same call
- there is no `-fuse-ld`, `--ld-path`, `-B`, `-T`, `-specs`, `-r`, `-static-pie` or linker plugin option
- link-time optimization is off
- no environment variable selects a linker

Cross links, macOS and Windows targets keep the project's linker.

### Applying the choice

The [shim](../../internal/shim/delegate.zig) adds one option to an eligible command. It is `-fuse-ld=` for compilers that know the linker's name, and `--ld-path=` for Clang otherwise. The driver still chooses startup files, system libraries and search paths.

The shim adds the option even when the command goes through ccache, because ccache passes link commands on.

For Cargo, the linker is chosen through `rustc` options, and changing those rebuilds every crate. Gust therefore adds the option in the shim's `cc` entry point, which `rustc` calls for linking. That keeps Cargo's fingerprints unchanged.

`zig build` always uses Zig's own linker choice.

## Settings

| Value of `GUST_LINKER` | Effect |
| --- | --- |
| Unset or `default` | The project's linker |
| `auto` | The first tested linker |
| `mold`, `lld`, `wild` | That linker. If it is missing or fails its test, stop with an explanation |

The trace names the linker for each link, or the reason the original was kept. `gust doctor` lists the installed linkers and their test results.

## Failure handling

If an accelerated link fails, run the original command once.

| Second result | What the user sees |
| --- | --- |
| It works | A successful build, plus one clear warning that names the linker and the program. It appears even without `--trace` |
| It fails too | The original linker's error, because that is the message the project's users know |

A build that was cancelled is not retried. The original command overwrites any partial output.

## Implementation steps

1. Build the measurement fixture and record results for each linker, called directly.
2. Add link detection to the shim, with a trace and no other effect.
3. Add `GUST_LINKER` with explicit names for C and C++.
4. Add `auto`, the linker test and the `doctor` entries.
5. Add Rust.
6. Document the results and the cases that remain excluded.

## Checks

Build each fixture with the default linker and each supported one, then compare:

- program output and exit status
- exported and undefined symbols, symbol versions and visibility
- needed libraries, run paths, soname and interpreter
- build ID presence, stack permissions, RELRO and position-independent settings

Fixtures cover exceptions across a shared library, thread-local storage, constructors and destructors, weak symbols, static archives with duplicate members, `--whole-archive`, `--as-needed`, version scripts, large debug information and a Rust program with a C library.

Also test a missing symbol, a missing library, a linker that crashes, an unknown option, a response file and a cancelled link.

## Measurement

Link a small, a medium and a large program, with and without debug information. Compare each linker in alternating order. Report time, CPU time and peak memory. A linker that saves time but needs much more memory is reported that way, and `auto` may prefer a different one on a machine with little memory.

## Out of scope

Incremental linking, remote linking, link-time optimization and changing linkers for macOS or Windows.

## Open questions

- Do debuggers and profilers accept the debug information from each linker? Test with GDB and `perf`.
- Is the warning after a fallback useful on every build, or once per project and day?
