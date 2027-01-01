---
kind: cookbook
topic: development
audience: contributors, agents
---

# Develop Gust

Read [the brief](../brief.md), run `make plan`, then build and test from the repo root (requires Go 1.27.5, Git, Make, Bash; Zig 0.17.1 for embedded shim and compiler tests):

```sh
make build
make check
```

## Code map

| Path | Responsibility |
| --- | --- |
| `cmd/gust` | Entry point, signals, version |
| `internal/app` | CLI, build coordination, traces, Go shim fallback |
| `internal/zig` | Zig discovery, fingerprints, scanning, action keys, protocol |
| `internal/compiler` | Shared ELF, library, and sandbox helpers |
| `internal/cppcompile` | GCC flags, input discovery, action keys, worker sandbox |
| `internal/rustcompile` | `rustc` identity, dependency scans, action keys, worker sandbox |
| `internal/store` | Verified blobs, action records, safe staging |
| `internal/fleet` | Worker enrollment, scheduling, Sortie transport |
| `internal/relay` | Stream multiplexing and gateway relay |
| `internal/delta` | Pure-Go binary delta codec and base similarity matcher |
| `internal/worker` | Worker process, wire protocol, toolchain verification |
| `internal/traditional` | Make, CMake, Ninja, Cargo, and wrapper selection |
| `internal/cosmo` | Cosmopolitan (`cosmocc`/`cosmocross`) parsing, two-leg discovery, multi-output caching |
| `internal/repro` | `SOURCE_DATE_EPOCH` and `BUILD_PATH_PREFIX_MAP` ([reproducible-builds.org](https://reproducible-builds.org/)) |
| `internal/shim` | Universal Zig shim, embedding, socket protocol |
| `internal/upgrade` | Verified self-update |
| `internal/report` | Structured errors, hints, exit codes |
| `scripts` | Release tooling, benchmarks, end-to-end checks |
| `skills/gust` | Agent usage instructions |

See [architecture/build.md](../architecture/build.md) for the end-to-end build flow.

## Make targets

| Target | Purpose |
| --- | --- |
| `make plan` | List open roadmap tasks |
| `make build` | Build `bin/gust` |
| `make install` | Build and install to `BINDIR` (default `~/.local/bin`) |
| `make install-skill` | Link agent skill into `SKILLDIR` (default `~/.agents/skills`) |
| `make test` | Run unit tests |
| `make check` | Format, `go mod tidy -diff`, vet, race tests, doc tests |
| `make smoke` | End-to-end Zig example build |
| `make fleetcheck` | Distribution tests with simulated workers |
| `make wirecheck` | Verify Protocol v9 wire savings (edits, siblings, replays, upgrades) |
| `make containercheck` | Build in two throwaway Docker containers (default `debian:stable-slim`) |
| `make ccodecheck` | Verify Zig C-code and system-library cache |
| `make cosmocheck` | End-to-end Cosmopolitan (`cosmocc`, `cosmoc++`, cross drivers, Make, Ninja, CMake) |
| `make distcccheck` | Verify `distcc` over simulated Sortie |
| `make traditional-smoke` | Verify Make, Ninja, CMake, Cargo |
| `make shimcheck` | Verify embedded Zig shim |
| `make reprocheck` | Cross-dir/TZ/worker/tool [reproducibility checks](reproducible-builds.md) |
| `make enginecheck` | Verify comparison engines |
| `make engines` | Build comparison engines |
| `make enginebench` | Benchmark Go/Zig engine combinations |
| `make shimbench` | Benchmark compiler shim |
| `make input-check` | Reproduce C++ and Rust input experiments |
| `make links` | Check all external doc URLs |
| `make go-latest` | Compare pinned Go version with official feed |
| `make clean` | Remove `bin` and `dist` |

## Which checks to run

| Change | Run |
| --- | --- |
| Any | `make check` |
| Zig discovery, planning, cache | `make smoke` and `make ccodecheck` across [supported versions](verification.md) |
| Worker, transport, protocol | `make fleetcheck`, then [live check](fleet.md#check-enrolled-sortie-workers) |
| Shim | `GUST_BUILD_SHIM=on make build`, `make shimcheck`, `make enginecheck` |
| Make, CMake, Ninja, Cargo, wrappers | `make traditional-smoke` |
| C/C++ workers | Offline `cppcheck` below |
| Cosmopolitan (`internal/cosmo`) | `make check`, `make shimcheck`, `make cosmocheck` |
| `distcc` | `make distcccheck` |
| Performance | [Paired comparison](verification.md#compare-two-gust-revisions) |
| Release tooling | [Release rehearsal](../../RELEASES.md) |

Offline C/C++ worker check (Linux x86-64 with Bubblewrap, GCC, CMake, Ninja, Make): compares plain vs stand-in-worker builds for both generators, replays offline, edits/adds headers, breaks a source, and tests nested Gust (`--part projects` or `--part nested` selects one half):

```sh
make build
scripts/headless.sh go run ./scripts/cppcheck --gust bin/gust
```

Offline Rust worker check (Linux x86-64 with Bubblewrap, native Rust, C toolchain, util-linux `script`): checks bytes, clean replay, edits, errors, worker loss, full local queue, terminal input, and interruption. Pass real compiler paths if `PATH` uses a dispatcher; add `-rustc-on-path` to verify enrolled-compiler selection, or `-native-link` (with GNU driver and system/bundled linker) to byte-compare a thin-LTO binary, build script, and proc macro (checks local build-script execution and macro loading on client and worker):

```sh
scripts/headless.sh go run ./scripts/rustcheck -gust bin/gust -rustc /usr/bin/rustc -cargo /usr/bin/cargo
```

## Test settings

| Variable | Effect |
| --- | --- |
| `GUST_BUILD_SHIM` | `auto`, `on`, or `off` for embedding Zig shim |
| `GUST_HEADLESS_MEMORY`, `GUST_HEADLESS_TASKS` | [Headless resource limits](headless.md#resource-limits) |
| `GUST_TEST_CLONE_DIR` | Reflink-capable directory for clone tests |
| `GUST_TEST_ZIG` | Zig binary for real compiler tests (skipped if unset) |
| `GUST_TEST_SHIM` | Native shim binary under test |
| `GUST_TEST_RUSTC` | Real `rustc` for Rust wrapper tests |
| `GUST_TEST_UPDATE_FROM`, `GUST_TEST_UPDATE_TAG` | Release dir and tag for packaged update test |

## Before you commit

1. Update owning docs, [CHANGELOG.md](../../CHANGELOG.md), and [plan.md](../roadmaps/plan.md).
2. Run applicable checks.
3. Stage explicit paths; leave unrelated work intact.
4. Write a concise commit message with no tool attribution.
5. Push, run `make plan`, and continue.
