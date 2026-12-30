---
kind: cookbook
topic: Make and Cargo
audience: users, operators, contributors
---

# Use existing compiler wrappers

Gust runs Make or Cargo on your computer. It selects installed wrappers for
the compiler processes they start. These tools keep their own caches and
worker settings. The [Sortie pool](fleet.md) serves Zig builds.

## Make and direct C or C++ builds

From a Make project, keep your usual targets and parallelism. Trace output
on stderr shows which compiler commands reach a wrapper.

```sh
gust --trace make -j4
```

Gust puts temporary shims first on the build's `PATH` for installed commands
named `cc`, `c++`, `gcc`, `g++`, `clang` and `clang++`. This covers recipes
that use `$(CC)`, `$(CXX)` or a compiler name directly. It leaves compiler
variables, Make flags and the recursive jobserver intact. An absolute
compiler path or a different name such as a prefixed cross compiler bypasses
these shims. Each of the six names also works directly after `gust`.

| Installed tools and settings | Automatic selection |
| --- | --- |
| ccache and distcc with a nonempty `DISTCC_HOSTS` | ccache first, distcc on misses through `CCACHE_PREFIX` |
| ccache | ccache alone, respecting an existing `CCACHE_PREFIX` |
| distcc with a nonempty `DISTCC_HOSTS` | distcc |
| sccache | sccache |
| No eligible tool | Original compiler |

The first eligible row wins. An existing `CCACHE_PREFIX`, even an empty
one, takes precedence over the automatic prefix. An explicit `CCACHE_DISABLE`
skips automatic C and C++ cache selection. Configure only trusted distcc
hosts with matching compilers. Gust starts no distccd listener.

## Cargo

From a Rust project, run the usual build. With sccache installed, the trace
reports the selected Rust compiler wrapper.

```sh
gust --trace cargo build
```

Gust sets `RUSTC_WRAPPER` to sccache for this command. Incremental Rust
compilations cannot use the sccache result cache, so Gust also sets
`CARGO_INCREMENTAL=0` when it finds no explicit incremental setting.
The existing Cargo profile or environment takes precedence.

Gust leaves Cargo in control when it detects an existing compiler or
workspace wrapper, including an empty `RUSTC_WRAPPER`. Its conservative
configuration scan also defers to Cargo for `--config`, `-C`, configuration
includes and unreadable config files. A trace confirms wrapper selection.
Use the wrapper's statistics to confirm a cache hit.

## Keep builds local

Use `--local` to skip automatic distcc and sccache selection. Gust allows
local ccache with its prefixes and remote storage disabled.

```sh
gust --local make
```

Use `--no-cache` to skip all automatic wrapping. Both options preserve
wrappers the project or user already configured.

```sh
gust --no-cache cargo build
```

## Verify the integration

From the Gust checkout, build the CLI and run an offline smoke test with
recording wrappers. It requires Make, C and C++ compilers, Cargo and Rust.
It compares object files, checks recursive Make and builds a Rust library.

```sh
make build
scripts/traditional-smoke.sh
```

With ccache, distcc and sccache installed, verify real cache hits with
temporary cache directories, localhost-only distcc and a private sccache
Unix socket. Both modes run [headlessly](headless.md).

```sh
scripts/traditional-smoke.sh --installed
```
