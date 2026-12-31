---
kind: design
topic: Zig workers
audience: contributors
status: in progress
---

# Compile Zig on Gust workers

**This is Gust's main feature, and it has priority over every other worker type.** It is released and runs on the project's Sortie machines. This page explains how it works and what comes next.

## Goal

`gust zig build` uses every machine the user enrolled, without changes to the project. Results are identical to a local build, and a lost machine never breaks one.

## Current behavior

| Capability | State |
| --- | --- |
| `zig build`, `build-exe`, `build-lib`, `build-obj`, `test` and `run` | Released |
| Zig 0.17.1 and 0.16.0 | Released |
| Cross-compilation for other systems and processors | Released |
| Local cache and a cache on each worker | Released |
| Automatic Zig installation on a worker, verified by checksum | Released |
| Local retry when a worker fails | Released |
| Sessions that stay open between builds | [Implemented](sessions.md) |
| Parallel jobs on one worker | [Implemented](worker-slots.md) |
| Modules, generated Zig files, embedded files and fetched packages | Works |
| The compiled `build.zig`, with its imports and packages | [Cached on the client](../architecture/build.md#the-build-script) with Zig 0.17 on Linux |
| C sources, the C library and system libraries | [Cached on Linux clients](zig-c-code.md), never sent to a worker |
| `@cImport` in Zig 0.16 and `translate-c` steps | Zig handles these locally, without caching |
| Clients other than Linux x86-64 | Local cache only |

A local test on 2026-12-31 fetched a package with `zig fetch`, built the project and deleted Zig's outputs. The second build was a full cache hit. Zig 0.16 and later unpack packages into `zig-pkg` inside the project, so Gust sees them as ordinary project files.

## Design

### How a job runs

1. Zig's build runner starts a compiler for one program, library, object or test. The [shim](../architecture/build.md#delivering-a-compiler-reply) passes the call to the coordinator.
2. Gust resolves the native target into an explicit one, so a worker cannot compile for its own processor by mistake.
3. It finds and hashes every source, then calculates the action key.
4. The local cache answers if it can. No worker is contacted.
5. Otherwise a worker receives the arguments and the hashes of the inputs. It asks only for files it does not have.
6. The worker recreates the sources in an empty directory and checks that it arrives at the same key.
7. It compiles and returns the compiler's reply with every output file.
8. The client checks its sources again, verifies each output, stores the result and hands the original reply to Zig.

Linking, installing and running tests stay on the client. One compilation always runs on one machine, because Zig analyzes a module and its imports together. [Decision 0001](../decisions/0001-compiler-boundary.md) has the details.

### What makes a result reusable

The key covers the ordered compiler arguments, the target and processor features, each input path and its content, the Zig version and the fingerprint of the compiler and its library. Zig's own list of the files it read must match the planned files. Anything else goes back to Zig.

## Next improvements

In order of expected value for real projects:

### 1. Use workers only when they help

**Done.** The client compiles first, and only the overflow goes to workers. See the [scheduling design](scheduling.md).

### 2. C sources and `@cImport`

The [design for C code](zig-c-code.md) covers the first step, a cache on the client. The points below remain for workers.

Only programs for an explicit target can travel. A native one uses the client's own C library.

- Treat C files listed on the command line as inputs, along with their flags.
- Find their headers with the method from the [C and C++ design](cpp-workers.md#finding-inputs), using the project's own Zig as the compiler.
- Extend the toolchain fingerprint to Zig's bundled C library sources, but only for these jobs. Reading them for every build would slow down pure Zig projects.
- Start with C code that includes only project headers and Zig's own C library. Add system headers later, for the local cache only.

### 3. System libraries

Linking against a system library reads files that a worker may not have. Hash the library files that Zig reports and use the local cache. Never send them to a worker or take the worker's version.

### 4. More than one job per worker

Workers now run several compiles within a CPU-based limit. The [worker slots design](worker-slots.md) describes how streams and compile capacity are limited separately. Measure compile memory and thread use on larger projects before adding weighted slots.

### 5. Less traffic

- Announce output hashes before sending, so the client can skip files it already has.
- Check a reused session together with its first job, which saves one round trip.
- Compress large debug outputs only as much as the connection justifies.

### 6. More clients

A macOS or ARM64 client can use the same Linux workers if both have the same Zig version and an identical library directory. The compiler programs differ between platforms, so the fingerprint must compare the library and version, plus a checksum of the official archive for each platform. Zig must also produce identical output on both. This needs proof before it is offered.

### 7. New Zig versions

A new version needs its archive checksum, a check of the compiler protocol and the full test suite. The [cookbook](../cookbook/zig-version.md) describes the steps. Development versions run without caching.

### 8. Cache limits on workers

`gust cache` manages the client only. Add a way to show and limit the cache on each enrolled worker.

## Settings

The existing [worker settings](../contracts/configuration.md) apply. `GUST_ROUTE` and `GUST_LOCAL_JOBS` control the split.

## Failure handling

| Event | Result |
| --- | --- |
| The worker disappears | The job runs on the client |
| The worker's Zig differs | It receives no source, and the check names the difference |
| A source changes during the job | The result is discarded, and Zig compiles the new version |
| The compiler reports an error | Zig runs the original command, so the user sees the normal message |
| A stored file is damaged | It is requested or compiled again |
| Zig read a file Gust did not expect | The result is discarded, and Zig compiles locally |

## Implementation steps

1. ~~Local and remote scheduling, with live measurements.~~ Done.
2. The [larger Zig project](project-coverage.md) as a test, with expected coverage for each case above.
3. C sources with project headers on the local cache, then on workers.
4. System libraries on the local cache.
5. Transfer improvements and a second job slot, if the measurements support them.
6. Worker cache limits.
7. macOS and ARM64 clients.

## Checks

- The [fleet checker](../cookbook/fleet.md) proves where each job ran, compares results and covers every failure above. It runs offline by default and on live workers on request.
- Each new input type gets a test that changes, adds and removes such an input.
- Both supported Zig versions run every check.
- Outputs from workers match local ones, including debug information.

## Measurement

Compare plain Zig, Gust without workers, and Gust with one and four workers. Use the generated project at three sizes and at least one public project. Report time, client CPU, transferred bytes and the share of cached jobs.

## Out of scope

Splitting one compilation between machines, remote test execution, and `--watch` or incremental builds.

## Open questions

- Does Zig produce identical bytes on different host platforms for the same target?
- What share of public Zig projects includes C code? The project survey should answer this.
