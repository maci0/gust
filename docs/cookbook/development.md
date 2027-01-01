---
kind: cookbook
topic: development
audience: contributors, agents
---

# Develop Gust

Read the [brief](../brief.md) and run `make plan` first. Then build and test from the repository root.

```sh
make build
make check
```

You need Go 1.27.5, Git, Make and Bash. Zig 0.17.1 is needed for the embedded shim and the compiler tests.

## Code map

| Path | Responsibility |
| --- | --- |
| `cmd/gust` | Entry point, signals and version |
| `internal/app` | Command line, build coordination, traces and the shim's Go counterpart |
| `internal/zig` | Zig discovery, fingerprints, input scanning, action keys and compiler protocol |
| `internal/compiler` | ELF, library and sandbox helpers shared by the native compilers |
| `internal/cppcompile` | GCC options, input discovery, action keys and isolated worker execution |
| `internal/rustcompile` | Rust compiler identity, dependency scans, action keys and isolated worker execution |
| `internal/store` | Verified blobs, action records and safe output staging |
| `internal/fleet` | Worker enrollment, scheduling and Sortie transport |
| `internal/relay` | Many worker streams over one connection, and the relay that runs on a gateway |
| `internal/delta` | Deterministic pure-Go binary delta codec and base similarity matcher |
| `internal/worker` | Worker process, wire protocol and toolchain verification |
| `internal/traditional` | Make, CMake, Ninja, Cargo and compiler wrapper selection |
| `internal/rebrewcompile` | Admission and object validation for the private Rebrew compiler handoff |
| `internal/cosmo` | Cosmopolitan (`cosmocc` / `cosmocross`) driver parsing, two-leg dependency discovery and verified multi-output caching |
| `internal/repro` | `SOURCE_DATE_EPOCH` and `BUILD_PATH_PREFIX_MAP` as [reproducible-builds.org](https://reproducible-builds.org/) defines them |
| `internal/shim` | The universal Zig shim, its embedding and socket protocol |
| `internal/upgrade` | Verified self-update |
| `internal/report` | Error kinds, hints and exit codes of Gust's own commands |
| `scripts` | Release tooling, benchmarks and end-to-end checks |
| `skills/gust` | Instructions for agents that use Gust |

The [architecture guide](../architecture/build.md) follows one build through these packages.

## Make targets

| Target | Purpose |
| --- | --- |
| `make plan` | Print open tasks from the roadmap |
| `make build` | Build `bin/gust` |
| `make install` | Build and install to `BINDIR`, by default `~/.local/bin` |
| `make install-skill` | Link the agent skill into `SKILLDIR`, by default `~/.agents/skills` |
| `make test` | Run unit tests |
| `make check` | Check formatting, modules, vet, race tests and documentation |
| `make smoke` | Build the Zig example end to end |
| `make fleetcheck` | Test distribution with simulated workers |
| `make wirecheck` | Verify Protocol v9 wire byte reduction across edits, siblings, replays and upgrades |
| `make kernelwire` | Set `KERNEL_ARCHIVE` to a trusted Linux source tarball to compare [cold Linux worker traffic](../reports/wire.md#kernel-build) and plain build artifacts on Linux x86-64 |
| `scripts/headless.sh go run ./scripts/wirebench --save-pairs .scratch/wire-pairs` | Save real Zig outputs in a new directory for [full round-trip measurements](../reports/wire.md#sender-and-receiver-together) |
| `scripts/headless.sh go test ./internal/worker -run '^$' -bench WorkerTransfer -cpu 1` | Compare [framing, verified sends and delta reconstruction](../reports/wire.md#incremental-output-processing) |
| `make containercheck` | Build in two throwaway Docker containers. Needs a local image, by default `debian:stable-slim` |
| `make ccodecheck` | Test the cache for Zig programs with C code and system libraries |
| `make cosmocheck` | Test Cosmopolitan (`cosmocc`, `cosmoc++`, cross drivers, Make, Ninja and CMake) end to end |
| `make distcccheck` | Test distcc over a simulated Sortie connection |
| `make rebrew-stock-check` | Check the stock Rebrew OCI frontend with CMake and Verify using [synthetic inputs](../reports/rebrew.md#stock-runtime-boundary) |
| `make traditional-smoke` | Test Make, Ninja, CMake and Cargo |
| `make shimcheck` | Test the embedded Zig shim |
| `make reprocheck` | Compare outputs across directories, time zones, workers and tools for [reproducible builds](reproducible-builds.md) |
| `make enginecheck` | Verify the comparison engines |
| `make engines` | Build the comparison engines |
| `make enginebench` | Time the Go and Zig component combinations |
| `make shimbench` | Time the compiler shim |
| `make input-check` | Reproduce the C++ and Rust input experiments |
| `make links` | Request every external link in the documentation |
| `make go-latest` | Compare the pinned Go version with the official feed |
| `make clean` | Remove `bin` and `dist` |

## Which checks to run

| Change | Run |
| --- | --- |
| Any change | `make check` |
| Zig discovery, planning or cache | `make smoke` and `make ccodecheck` with both [supported versions](verification.md) |
| Worker, transport or protocol | `make fleetcheck`, then the [live check](fleet.md#check-enrolled-sortie-workers) |
| Shim | `GUST_BUILD_SHIM=on make build`, then `make shimcheck` and `make enginecheck` |
| Make, CMake, Ninja, Cargo or compiler wrappers | `make traditional-smoke` |
| C and C++ workers | The offline check below |
| Cosmopolitan (`internal/cosmo`) | `make check`, `make shimcheck` and `make cosmocheck` |
| distcc | `make distcccheck` |
| Performance | A [paired comparison](verification.md#compare-two-gust-revisions) |
| Release tooling | The [release rehearsal](../../RELEASES.md) |

Run the offline C and C++ worker check on Linux x86-64 with Bubblewrap, GCC, CMake, Ninja and Make. It builds one CMake project plainly and through a local stand-in worker, for both generators, and compares objects, libraries, the program and messages. It then repeats the build without the worker, edits and adds headers, and breaks a source. The nesting checks cover recursive builds, shell wrappers and `--local` inside and outside the shell. They compare objects against plain builds and check where compilation ran. `--part projects` or `--part nested` runs one half.

```sh
make build
scripts/headless.sh go run ./scripts/cppcheck --gust bin/gust
```

Run the offline Rust worker checks on Linux x86-64 with Bubblewrap, a native Rust toolchain, the usual C compiler and archive tools, and util-linux `script`. Build Gust first. The fixtures check output bytes, clean replay, input edits, compiler errors, worker loss, dispatch with a full local queue, terminal input and interruption. Supply the installed compiler directly when your search path uses a toolchain dispatcher. Use `-rustc-on-path` with a different installed compiler to check that Cargo uses the enrolled compiler.

```sh
scripts/headless.sh go run ./scripts/rustcheck -gust bin/gust -rustc /usr/bin/rustc -cargo /usr/bin/cargo
```

On Linux x86-64 with a supported GNU driver and system or Rust-bundled linker, add `-native-link` to compare a thin-LTO executable, its build script and its proc macro byte for byte with direct Cargo links. Pass the official Cargo and rustc binaries to exercise Rust's bundled LLD. The fixture checks that Cargo executes the build script on the client and that rustc can load the worker-linked macro on the client and in the worker sandbox.

## Test settings

| Variable | Effect |
| --- | --- |
| `GUST_BUILD_SHIM` | `auto`, `on` or `off` for embedding the Zig shim |
| `GUST_HEADLESS_MEMORY`, `GUST_HEADLESS_TASKS` | [Limits](headless.md#resource-limits) for a headless command |
| `GUST_TEST_CLONE_DIR` | Directory on a file system with clones, for the output test |
| `GUST_TEST_ZIG` | Zig executable for the real compiler tests. Without it they are skipped |
| `GUST_TEST_SHIM` | Native shim to exercise in tests |
| `GUST_TEST_RUSTC` | Real rustc for the Rust wrapper tests |
| `GUST_TEST_UPDATE_FROM`, `GUST_TEST_UPDATE_TAG` | Release directory and tag for the packaged update test |

## Before you commit

1. Update the page that owns the changed behavior, the [changelog](../../CHANGELOG.md) and the [plan](../roadmaps/plan.md).
2. Run the checks for the change.
3. Stage explicit paths. Leave unrelated work alone.
4. Describe the change in the commit message, with no tool attribution.
5. Push, then run `make plan` and continue.
