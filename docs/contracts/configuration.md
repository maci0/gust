---
kind: contract
topic: configuration and files
audience: users, operators, contributors
---

# Configuration

Gust works without a configuration file. The only saved setting is the list of trusted workers.

## Order of precedence

For worker selection, the first match wins.

1. `--workers` and `--via` on the command line
2. `GUST_WORKERS`, `GUST_VIA` and `GUST_SORTIE`
3. The saved worker file
4. No workers, which means local compilation

Setting `GUST_WORKERS` or `--workers` ignores the saved file completely, including its gateway and Sortie path. Supply those again if you need them. Gust never reads worker settings from a project, so a checkout cannot choose where its source is sent.

## Environment variables

| Variable | Default | Effect |
| --- | --- | --- |
| `GUST_WORKERS` | saved list | Comma- or space-separated `gust-` sessions. `off` compiles locally |
| `GUST_VIA` | saved value | SSH alias of the machine that runs Sortie |
| `GUST_SORTIE` | `sortie` | Path of the Sortie executable on that machine |
| `GUST_WORKER_BIN` | this executable | Linux x86-64 Gust binary to install on workers. Required when the client runs another platform |
| `GUST_ROUTE` | `auto` | Where Zig cache misses compile while workers are enrolled. `auto` fills the client first and sends the overflow to workers. `remote` sends every miss to a worker, which keeps the client free but is often slower. `local` uses no workers |
| `GUST_LOCAL_JOBS` | calculated | How many Zig compilers run on the client at once while workers are enrolled, from 1 to 1024. The default is the CPU count, at most one per GiB of available memory and never less than one |
| `GUST_KEEPALIVE` | `10m` | How long an unused worker session stays open for the next build, from `1s` to `24h`. `off` closes sessions with each build |
| `GUST_WORKER_SLOTS` | `0` | Streams per worker, from `0` to `64`. Zero uses twice the worker's effective CPU count, capped at 64. Workers without a capacity report use one stream |
| `GUST_CONFIG` | see [files](#files) | Location of the worker file |
| `GUST_CACHE_DIR` | see [files](#files) | Location of the client cache |
| `GUST_ZIG` | `zig` | Zig executable, by path or name |
| `GUST_ZIG_SHIM` | `auto` | `auto`, `zig`, `go` or an absolute path to a trusted shim |
| `GUST_TRACE` | off | `1` for readable traces, `json` for Zig events as JSON |
| `GUST_DISTCC` | off | `sortie` sends C and C++ cache misses to [distcc on enrolled sessions](../cookbook/distcc.md) |
| `GUST_DISTCCD` | `distccd` | Absolute path of distccd on those sessions |

Gust also respects the usual settings of the tools it wraps, such as `DISTCC_HOSTS`, `CCACHE_PREFIX`, `RUSTC_WRAPPER` and `ZIG_GLOBAL_CACHE_DIR`. The [wrapper guide](../cookbook/traditional.md) explains how each one affects the selected route.

Variables beginning with `GUST_INTERNAL_` pass state between Gust's own processes. Never set them. The [development guide](../cookbook/development.md#test-settings) covers variables used by builds and tests.

## Worker file

`gust workers set` writes this file and `gust workers clear` empties it. This example uses a gateway.

```json
{
  "workers": ["gust-1", "gust-2"],
  "via": "buildhost",
  "sortie": "go/bin/sortie",
  "slots": 0
}
```

Worker names must begin with `gust-`. Duplicate names, unsafe host names and shell syntax are rejected.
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
