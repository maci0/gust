---
kind: index
topic: adapting a project for distributed compilation
audience: project maintainers, agents
---

# Project guides

## Quick start

With [Gust installed](../../README.md#quick-start) and [workers enrolled](../cookbook/sortie.md), run the usual build with a trace. For a Zig project, run this in the project root.

```sh
gust --trace=json zig build
```

**One executable can use multiple machines when its build has independent compiler calls.** If your build already has them, try it unchanged. If the compiler takes all sources in one call, adding workers alone cannot divide that call. The [diagram](../../README.md#how-distributed-compilation-works) shows how two separate jobs contribute to one program.

## Choose a language

Link the language page directly from your project's build instructions. Each guide explains how to inspect your build, make the smallest useful change, run an example and verify the result.

| Project guide | What can run at the same time | Where the example finishes |
| --- | --- | --- |
| [Zig](zig.md) | Independent object builds from `build.zig` | Zig links the calculator on your machine. |
| [C and C++](c-cpp.md) | Separate GCC or Clang compilations | The local driver links the objects into one program. |
| [Fil-C](c-cpp.md#fil-c) | Separate supported Fil-C object builds | The Fil-C driver links locally. |
| [Rust](rust.md) | Independent Cargo library crates | A worker or your machine builds the final binary. |
| [Go](go.md) | Packages whose imports are ready | Go links the command locally. |
| [Hare](hare.md) | Independent module builds and ready QBE jobs | Assembly and linking run locally. |
| [C3](c3.md) | Explicit portable object builds | The local C driver links the calculator. |

## Check an existing build

1. Compare with a clean build using the original toolchain, target, flags and tests. Keep the build usable without Gust.
2. Check the [trace](../contracts/cli.md) for completed `remote` events with **different workers** and `cached=false`. A worker reservation alone does not prove compilation. Cache hits can leave all workers idle.
3. Change one component and check which outputs rebuild. Measure both clean and incremental builds before keeping a new split. For small jobs, setup and transfers can cost more than local compilation.

For supported platforms, local-only compilers and builds delegated to other tools, see the [language support table](../contracts/languages.md). For connection failures, see [worker troubleshooting](../cookbook/troubleshooting.md).
