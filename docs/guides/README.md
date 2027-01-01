---
kind: index
topic: adapting a project for distributed compilation
audience: project maintainers, agents
---

# Project guides

## Quick start

With [Gust and two workers ready](#set-up-the-examples), run the usual build with a trace. For a Zig project, run this in the project root.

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

## Set up the examples

These guides follow the source tree. Gust 0.10.1 predates the Go, C3, Hare, Clang worker and Fil-C features. To use the matching executable without replacing your installed version, start in a [Gust checkout](https://github.com/ywy50/gust) with Go 1.27.5, Git and Make. Zig 0.17.1 enables the native shim. The Go fallback works without Zig for the other languages.

```sh
make build &&
export PATH="$PWD/bin:$PATH" &&
gust version
```

Workers receive source inputs and return executable code. Choose two **trusted** Linux x86-64 machines. For [Sortie](../cookbook/sortie.md), replace the names below with your allocated sessions. Setting workers replaces the saved list, so include every worker you want to keep. Skip this step if the correct workers are already enrolled. [SSH and container setup](../cookbook/providers.md) uses a different provider.

```sh
gust workers set gust-1 gust-2 &&
gust workers list
```

The list shows enrollment. `gust workers check` tests Zig specifically. To verify another toolchain, run the corresponding guide and check which workers actually compiled its inputs.

## Check an existing build

1. Compare with a clean build using the original toolchain, target, flags and tests. Keep the build usable without Gust.
2. Check the [trace](../contracts/cli.md) for completed `remote` events with **different workers** and `cached=false`. A worker reservation alone does not prove compilation. Cache hits can leave all workers idle.
3. Change one component and check which outputs rebuild. Measure both clean and incremental builds before keeping a new split. For small jobs, setup and transfers can cost more than local compilation.

For supported platforms, local-only compilers and builds delegated to other tools, see the [language support table](../contracts/languages.md). For connection failures, see [worker troubleshooting](../cookbook/troubleshooting.md).
