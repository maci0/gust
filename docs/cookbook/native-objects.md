---
kind: cookbook
topic: parallel C, C++ and Fil-C compilation
audience: users
---

# Build one C or C++ executable on two workers

**The workers compile separate source files at the same time. Your machine links both object files into one program.** This works when the build already has an independent compiler command for each source.

The [C example](../../examples/c/Makefile) builds just `north` when you request that target.

| Where | Input | Output |
| --- | --- | --- |
| Worker 1 | [north.c](../../examples/c/src/north.c) defines `main` | `north.o` |
| Worker 2 | [compass.c](../../examples/c/src/compass.c) implements `compass_announce` | `compass.o` |
| Your machine | `north.o` and `compass.o` | One executable named `north` |

Either worker can take either source. The shared [header](../../examples/c/src/compass.h) declares the function, so neither compilation waits for the other.

## Adapt your project

1. If your build already runs one `-c` command per source, keep your code and build rules. Allow at least two jobs.
2. If everything compiles in one command, give each source a separate object target. Move independent functions into their own source files if needed. Declare their interfaces in headers and track header dependencies on each object.
3. Make the executable depend on both objects. Keep the original compile flags on each compile and the original link flags and libraries on the final link. With CMake, list both sources on one executable target. A unity build can combine them back into one job.

## Try it

Use Linux x86-64, GNU Make and Gust on your `PATH`. Enroll two trusted Linux x86-64 workers with Bubblewrap using [Sortie](sortie.md#enroll-sessions-once) or [another provider](providers.md). Workers receive source files and return executable code.

Run one example from the Gust checkout. `-B` asks Make to rerun the recipes and `-j2` allows both compiles together. For this demonstration, `GUST_ROUTE=remote` offers eligible work to workers first and `GUST_WORKER_SLOTS=1` limits each machine to one active job. Normal builds can omit both settings to use local capacity first.

### C

Build with GCC and check that the program prints `north`.

```sh
GUST_ROUTE=remote GUST_WORKER_SLOTS=1 gust --trace=json make \
    -C examples/c -B -j2 CC=gcc BUILD=build/gcc build/gcc/north
./examples/c/build/gcc/north
```

### C++

The [C++ Makefile](../../examples/cpp/Makefile) compiles [north.cpp](../../examples/cpp/src/north.cpp) and [compass.cpp](../../examples/cpp/src/compass.cpp) against [compass.hpp](../../examples/cpp/src/compass.hpp). Build with G++ and check for `north`.

```sh
GUST_ROUTE=remote GUST_WORKER_SLOTS=1 gust --trace=json make \
    -C examples/cpp -B -j2 CXX=g++ BUILD=build/g++ build/g++/north
./examples/cpp/build/g++/north
```

For [Clang](traditional.md#clang-workers), replace all occurrences of `gcc` with `clang` in the C example or `g++` with `clang++` in the C++ example. Each driver gets its own output directory.

### Fil-C

With the [Fil-C 0.687 musl package](traditional.md#fil-c) on `PATH`, keep the separate object rules and let the Fil-C driver perform the local link too. Build the C example with `filcc`. For C++, replace `g++` with `fil++` throughout the C++ example.

```sh
GUST_ROUTE=remote GUST_WORKER_SLOTS=1 gust --trace=json make \
    -C examples/c -B -j2 CC=filcc BUILD=build/filcc build/filcc/north
./examples/c/build/filcc/north
```

Check the program output. Fil-C can produce different bytes across plain builds. The [Fil-C comparison](../reports/filc.md) covers symbols, behavior and replay.

## Verify both workers compiled

Read the JSON lines on standard error. Expect one `remote` event per source, with the two source names in `name`, **different** `worker` values and `cached: false` on both. The `command` is `gcc` for GCC and G++, `clang` for either Clang driver or `filc` for either Fil-C driver. A `local` link is expected.

- A `hit` or `cached: true` means reuse. Make's `-B` leaves Gust's caches intact. Edit both sources to exercise both compiles again.
- One worker name means one machine handled both jobs. Even with two slots available across the fleet, the first job can finish before a second worker is ready.
- For a local compile, check the trace reason, [driver and flag restrictions](traditional.md#workers-for-c-and-c) and [worker connectivity](troubleshooting.md). A successful build alone can hide a local retry.

With two offline worker processes, GCC/G++ 16.2.1 and Clang/Clang++ 23.1.7 each placed the two compiles on distinct workers. Both objects and the linked program matched plain Make byte for byte for each driver. The Fil-C example requires the separate distribution.
