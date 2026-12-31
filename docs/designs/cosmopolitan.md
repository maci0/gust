---
kind: design
topic: Cosmopolitan toolchain support
audience: contributors
status: implemented
---

# Cache Cosmopolitan builds transparently

## Goal

Users should be able to prefix Cosmopolitan builds with `gust` — directly (`gust cosmocc`, `gust cosmoc++`, `gust x86_64-unknown-cosmo-cc`, `gust aarch64-unknown-cosmo-cc`, and their C++ and `unknown-unknown-cosmo-*` counterparts) or through `gust make`, `gust ninja` and `gust cmake` — and reuse verified multi-architecture objects without changing the project or installing `ccache`.

## Current behavior

`gust` only recognizes `cc`, `c++`, `gcc`, `g++`, `clang`, `clang++` and `rustc` in [`internal/traditional`](../../internal/traditional/run.go) and [`internal/shim/delegate.zig`](../../internal/shim/delegate.zig). Direct `gust cosmocc` fails as an unknown command. Under `gust cmake`, `gust-cc` wraps `cosmocc` with `ccache` when installed, which drops `.aarch64/*.o` companions on cache hits and breaks linking (see the [Cosmopolitan research](../research/cosmopolitan.md)).

## Design

Add a dedicated `internal/cosmo` package backed by Gust's verified SHA-256 `internal/store`, and route all eight Cosmopolitan drivers to it through both the CLI and the universal shim.

### Recognized drivers

| Driver | Kind | Default language |
| --- | --- | --- |
| `cosmocc`, `unknown-unknown-cosmo-cc` | Fat (`x86_64` + `aarch64`) | C |
| `cosmoc++`, `unknown-unknown-cosmo-c++` | Fat (`x86_64` + `aarch64`) | C++ |
| `x86_64-unknown-cosmo-cc` | Single (`x86_64`) | C |
| `x86_64-unknown-cosmo-c++` | Single (`x86_64`) | C++ |
| `aarch64-unknown-cosmo-cc` | Single (`aarch64`) | C |
| `aarch64-unknown-cosmo-c++` | Single (`aarch64`) | C++ |

### Eligible compilations

Only single-source compile-only (`-c`) invocations with recognized flags are cached. Linking, preprocessing-only (`-E`, `-M`, `-MM`), assembly (`-S`), stdin (`-`), precompiled headers, response files (`@file`), plugins, coverage/profile flags, `-save-temps`, `-v`, `-MQ` on fat drivers, arguments with spaces on fat drivers, `BUILDLOG`, `DEPENDENCIES_OUTPUT`, `SUNPRO_DEPENDENCIES`, and any unrecognized option pass through unchanged to the real driver.

These cases also run the real driver without storing anything, because Gust cannot be sure of every input or output:

- A source or header with `__DATE__`, `__TIME__`, `__TIMESTAMP__`, `__has_include`, `__has_embed`, `.incbin` or `.include`. The dependency scan does not report what these depend on.
- `-march=native`, `-mtune=native`, and diagnostic formats other than `-fdiagnostics-color=`, which can write files of their own.
- A dependency file that the driver may leave out, an output directory that does not exist, or an output that is not a regular file.
- Inputs or a second dependency scan that differ after the compilation. The build keeps the compiler's output.

The compiler writes its messages to a pipe, so that Gust can store them. On a terminal, Gust adds `-fdiagnostics-color=always` to keep the colors. The flag is part of the key, so a log file never receives colors from a terminal build.

### Input discovery and cache key

1. **Toolchain fingerprint:** Memoize a SHA-256 digest in `<cache>/support/fingerprints/` keyed by path, size, mode, modification time and status change time of the driver script, `tlscc`, `fixupobj`, `mktemper`, the underlying compiler executables (`x86_64-linux-cosmo-gcc`/`g++`, `aarch64-linux-cosmo-gcc`/`g++` or `libexec/clang`), and their `cc1`/`cc1plus`/`as` binaries.
2. **Per-architecture dependency scan:** Never call `cosmocc -M` (which undefines `__x86_64__` and `__aarch64__`). Instead, for fat compiles run the x86_64 and aarch64 underlying compilers in parallel with `-M -MF <tmp>` using the exact predefined macros, `-include libc/integral/normalize.inc`, `-nostdinc`, `-isystem`, mode defines, user flags and `-Xx86_64`/`-Xaarch64` flags of each leg. For single-architecture compiles, run the matching cross-compiler with `COSMOS` and mode flags.
3. **Clock and edit safety:** Hash every discovered source and header file. Skip caching if any non-toolchain input contains `__DATE__`, `__TIME__` or `__TIMESTAMP__`, or if any input changed at or after scan start. Re-verify every input hash after compilation before saving to the store.
4. **Action key (`gust-cosmo-v1`):** Hash the format tag, driver identity, toolchain fingerprint, working directory, full argument vector, relevant environment variables (`MODE`, `COSMOS`, `SOURCE_DATE_EPOCH`, `CPATH`, `C_INCLUDE_PATH`, `CPLUS_INCLUDE_PATH`, `GCC_EXEC_PREFIX`, `COMPILER_PATH`, `LANG`, `LC_ALL`, `LC_CTYPE`, `LC_MESSAGES`, `LANGUAGE`, `GCC_COLORS`, `CCC_OVERRIDE_OPTIONS`), and the sorted list of discovered `(path, sha256)` pairs.

### Multi-output storage and restoration

Store every expected output file in one `store.Result`:

- Fat `-c`: `<out>` and `<dir>/.aarch64/<base>`, plus `<dep>` and `<dir>/.aarch64/<dep>` when `-MD`/`-MMD` creates them.
- Single-arch `-c`: `<out>`, plus `<dep>` when created.
- Captured `stdout` and `stderr` are stored in `Result.Reply` and replayed verbatim on cache hits.

On a hit, Gust validates all blobs, creates parent directories (including `.aarch64`), atomically restores every output file and touches the action record. Non-zero compiler exits are never cached.

### Shim and build-driver integration

- `cmd/gust/main.go` dispatches `gust-cosmo` self-symlinks to `app.CosmoShim`, matching `gust-cargo-rustc`.
- `internal/shim/delegate.zig` adds a `.cosmo` role for all eight drivers and detects Cosmopolitan compilers passed as the first argument to `gust-cc` (CMake). It forwards them to `GUST_INTERNAL_TRAD_COSMO` without injecting `ccache` or `sccache` settings.
- `internal/traditional` creates PATH shims for installed Cosmopolitan drivers during `gust make` and `gust ninja`, and installs the persistent CMake launcher during `gust cmake`, even when no `ccache`, `distcc` or `sccache` is installed. Outside Gust, the CMake launcher runs the original compiler directly.

## Settings

No new environment variables are introduced. Existing `GUST_CACHE_DIR`, `GUST_TRACE`, `--trace`, `--trace=json` and `--no-cache` apply. The eight Cosmopolitan compiler names are accepted directly after `gust`.

## Failure handling

| Event | Result |
| --- | --- |
| Unsupported option, link step or non-compile action | Passes straight through to the real compiler with original stdio and exit status |
| Dependency scan fails or toolchain layout is unfamiliar | Passes straight through to the real compiler |
| Compiler exits non-zero | Exact exit code, stdout and stderr are returned; nothing is cached |
| Input changes during compilation | Result is not cached; current compiler output still belongs to the build |
| Stored cache entry is damaged | Entry is skipped and the real compiler runs |
| `gust` runs outside a build tree configured with CMake | The persistent `gust-cc` launcher runs the original Cosmopolitan compiler directly |

## Implementation steps

1. Record Cosmopolitan primary-source research and this design.
2. Implement `internal/cosmo` with driver identification, strict option parsing, memoized toolchain fingerprinting, parallel two-leg dependency discovery, verified multi-output caching and unit tests.
3. Wire direct commands, `gust-cosmo` dispatch, `internal/traditional` Make/Ninja/CMake integration, `gust doctor` and `internal/shim/delegate.zig`.
4. Add `examples/cosmopolitan` and the deterministic headless checker `scripts/cosmocheck` (`make cosmocheck`).
5. Update documentation (`docs/contracts/cli.md`, `docs/cookbook/traditional.md`, `docs/cookbook/development.md`, `skills/gust/SKILL.md`, `CHANGELOG.md`, `docs/roadmaps/plan.md`) and verify with `make check`, `make shimcheck`, `make traditional-smoke` and `make cosmocheck`.

## Checks

- Unit tests in `internal/cosmo` covering driver matching, `.aarch64` path mangling, option allowlist/denylist, depfile parsing, clockless checks, cache hit/miss, header and arch-specific header invalidation, mode/env invalidation, compiler errors and corrupt cache recovery.
- Zig unit tests in `internal/shim/delegate.zig` covering all eight Cosmopolitan aliases, `gust-cc` CMake delegation, missing wrapper fallback and explicit `ccache` preservation.
- Unit tests in `internal/traditional` and `internal/app` covering Make/Ninja/CMake routing with and without `ccache`, direct CLI commands, completion, schema and `gust doctor`.
- End-to-end headless checker `make cosmocheck` against a real `cosmocc` installation verifying byte-for-byte parity, fat `.o` + `.aarch64/*.o` + depfile restoration, x86_64/aarch64 header invalidation, shadowed header invalidation, `cosmoc++`, single-arch cross compilers, `gust make`, `gust ninja`, `gust cmake` and plain CMake rebuilds.

## Measurement

Compare cold and warm `gust cosmocc` / `gust cosmoc++` / `gust make` builds on `examples/cosmopolitan` and multi-file C/C++ fixtures with `make cosmocheck` and `--trace=json`.

## Out of scope

- Distributed compilation of Cosmopolitan actions on remote workers (Sortie/SSH).
- Caching APE link steps (`apelink`).
- Modifying `binfmt_misc` or running APE executables under Wine.

## Open questions

- Should a later change add remote worker execution for `cosmocc` by shipping the portable APE toolchain bundle to workers?
