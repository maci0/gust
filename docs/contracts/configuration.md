---
kind: contract
topic: configuration and files
audience: users, operators, contributors
---

# Configuration

Gust works without a configuration file. The worker file records trusted workers, how to reach them, and their optional Rust compiler.

## Order of precedence

For worker selection, the first match wins.

1. `--workers` and `--via` on the command line
2. `GUST_WORKERS`, `GUST_VIA` and `GUST_SORTIE`
3. The saved worker file
4. No workers, which means local compilation

Setting `GUST_WORKERS` or `--workers` replaces the saved list and route, including its gateway and Sortie path. Supply those again if you need them. Cargo continues to use the saved Rust compiler. Gust never reads worker settings from a project, so a checkout cannot choose where its source is sent.

## Environment variables

| Variable | Default | Effect |
| --- | --- | --- |
| `GUST_WORKERS` | saved list | Comma- or space-separated `gust-` sessions. `off` compiles locally |
| `GUST_PROVIDER` | `sortie` | How Gust reaches the workers: `sortie`, `ssh` or a [command of your own](../cookbook/providers.md) with `{name}` and `{script}` |
| `GUST_VIA` | saved value | SSH alias of a gateway that runs the provider's command |
| `GUST_SORTIE` | `sortie` | Path of the Sortie executable, on the gateway if there is one |
| `GUST_WORKER_BIN` | this executable | Linux x86-64 Gust binary to install on workers. Required when the client runs another platform |
| `GUST_ROUTE` | `auto` for Zig, `remote` for Cargo | Where cache misses compile with workers enrolled. `auto` fills client slots first and sends overflow to workers. `remote` offers eligible misses to workers first. `local` uses the client |
| `GUST_LOCAL_JOBS` | calculated | How many Zig compilers run on the client at once while workers are enrolled, from 1 to 1024. The default is the CPU count, at most one per GiB of available memory and never less than one |
| `GUST_KEEPALIVE` | `10m` | How long an unused worker session stays open for the next build, from `1s` to `24h`. `off` closes sessions with each build |
| `GUST_WORKER_SLOTS` | `0` | Jobs that one worker may hold at the same time. Zero uses twice the worker's effective CPU count |
| `GUST_CONFIG` | see [files](#files) | Location of the worker file |
| `GUST_CACHE_DIR` | see [files](#files) | Location of the client cache |
| `GUST_ZIG` | `zig` | Zig executable, by path or name |
| `GUST_ZIG_SHIM` | `auto` | `auto`, `zig`, `go` or an absolute path to a trusted shim |
| `GUST_TRACE` | off | `1` for readable traces, `json` for Zig events as JSON |
| `GUST_RUST_LOCAL_JOBS` | `GUST_LOCAL_JOBS` if set, otherwise `2` | Simultaneous local Rust compiler processes in a distributed Cargo build |
| `GUST_RUST_SCAN_JOBS` | `2` | Simultaneous Rust dependency scans, independent of the local compiler limit |
| `GUST_RUST_LOCAL_PACKAGES` | none | Comma-separated Cargo package names to compile locally, including packages whose macros require private inputs |
| `GUST_RUSTC` | `rustc` in the worker enrollment, if set | Absolute path to the compiler Gust supplies to Cargo on local and distributed routes |
| `GUST_DISTCC` | off | `sortie` sends C and C++ cache misses to [distcc on enrolled sessions](../cookbook/distcc.md) |
| `GUST_DISTCCD` | `distccd` | Absolute path of distccd on those sessions |

Gust also respects the usual settings of the tools it wraps, such as `DISTCC_HOSTS`, `CCACHE_PREFIX`, `RUSTC_WRAPPER` and `ZIG_GLOBAL_CACHE_DIR`. The [wrapper guide](../cookbook/traditional.md) explains how each one affects the selected route.

Variables beginning with `GUST_INTERNAL_` pass state between Gust's own processes. Never set them. The [development guide](../cookbook/development.md#test-settings) covers variables used by builds and tests.

Cargo's default leaves local compile slots available for unsupported jobs and retries while eligible jobs fill enrolled workers. An explicit `GUST_ROUTE` selects the route after the client cache check. Cargo's `auto` can start a job in a free local slot and sends overflow to workers. It runs one compiler per action.

Rust builds open up to four Sortie connections per worker on demand and reuse idle connections. `GUST_WORKER_SLOTS` still limits concurrent job streams on the worker. All connections share the worker's cache and compile capacity, and close when Cargo finishes.

`gust workers set --rustc=/absolute/path/to/rustc NAME...` records a Rust compiler with the enrollment. `GUST_RUSTC` overrides the saved path for one invocation. Gust passes the selected path as `RUSTC`, including with `--local`, `--no-cache`, or `GUST_ROUTE=local`. The path must name an executable file on the client.

Explicit Cargo choices take precedence. Gust leaves `RUSTC`, `CARGO_BUILD_RUSTC`, `RUSTUP_TOOLCHAIN`, and a leading `+toolchain` argument to Cargo. It also defers to compiler declarations in Cargo config, explicit `--config` or `-C` arguments, and config files with includes, escapes, or unreadable contents. Implicit Rustup overrides and `rust-toolchain.toml` are outside this check. Use `+toolchain` to make such a choice explicit.

## Worker file

`gust workers set` writes this file and `gust workers clear` empties it. A new enrollment without `--rustc` clears any saved compiler. This example uses a gateway.

```json
{
  "workers": ["gust-1", "gust-2"],
  "via": "buildhost",
  "sortie": "go/bin/sortie",
  "rustc": "/absolute/path/to/rustc",
  "slots": 0
}
```

An optional `provider` field uses the same values as `GUST_PROVIDER`. Without it, the workers are Sortie sessions, and their names must begin with `gust-`. Other providers accept host and pod names. Duplicate names, unsafe names and shell syntax are rejected.
The optional `slots` field uses the same values as `GUST_WORKER_SLOTS`, which overrides it.

## Files

| Location on Linux | Contents |
| --- | --- |
| `~/.config/gust/workers.json` | Enrolled workers |
| `~/.cache/gust/actions` | Records of successful compilations |
| `~/.cache/gust/blobs` | Verified compiler outputs, stored by SHA-256 |
| `~/.cache/gust/shims` | The compiler shim, stored by its hash |
| `~/.cache/gust/support` | Small Zig helper sources and remembered answers about the toolchain |
| `~/.cache/gust/tmp` | Reserved for temporary files |

macOS uses the matching directories under `~/Library/Application Support` and `~/Library/Caches`. `XDG_CONFIG_HOME` and `XDG_CACHE_HOME` apply on Linux.

Sessions kept between builds use a private socket in `$XDG_RUNTIME_DIR/gust`, or `gust-UID` in the temporary directory.

Inside a Zig project, `gust` in the project's own Zig cache holds notes about outputs that Gust has verified. Deleting it is safe.

A worker keeps its executable, toolchains and own cache below `~/.cache/gust/worker` in its home directory. A gateway keeps only the executable there, for the [relay](../decisions/0005-relay.md).

The cache has no automatic size limit. [`gust cache`](cli.md#cache-maintenance) shows, verifies, prunes and clears it.
