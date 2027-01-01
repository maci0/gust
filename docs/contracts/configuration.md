---
kind: contract
topic: configuration and files
audience: users, operators, contributors
---

# Configuration

Gust needs no config file; the worker file stores enrolled workers, routing, and optional `rustc` path.

## Order of precedence

First match wins for worker selection:

1. `--workers` and `--via` CLI flags
2. `GUST_WORKERS`, `GUST_VIA`, and `GUST_SORTIE`
3. Saved worker file
4. None (local compilation)

Setting `GUST_WORKERS` or `--workers` replaces the saved list, gateway, and Sortie path (resupply if needed); Cargo still uses the saved `rustc`. Gust never reads worker settings from project checkouts.

## Environment variables

| Variable | Default | Effect |
| --- | --- | --- |
| `GUST_WORKERS` | saved list | Comma/space-separated `gust-` sessions (`off` = local only) |
| `GUST_PROVIDER` | `sortie` | `sortie`, `ssh`, or [custom command](../cookbook/providers.md) with `{name}` and `{script}` |
| `GUST_VIA` | saved value | SSH gateway alias running the provider command |
| `GUST_SORTIE` | `sortie` | Sortie binary path (on gateway if set) |
| `GUST_WORKER_BIN` | current binary | Linux x86-64 Gust binary to upload to workers (required on non-Linux-amd64 clients) |
| `GUST_ROUTE` | `auto` | `auto` (local first, overflow remote), `remote` (workers first), or `local` |
| `GUST_LOCAL_JOBS` | calculated | Concurrent local compilers with workers enrolled (1–1024; default = `max(1, min(CPUs, avail_GiB))`) |
| `GUST_KEEPALIVE` | `10m` | Idle session retention (`1s`–`24h`, or `off`) |
| `GUST_WORKER_SLOTS` | `0` | Max concurrent jobs per worker (`0` = 2× worker effective CPUs) |
| `GUST_CONFIG` | see [files](#files) | Worker file path |
| `GUST_CACHE_DIR` | see [files](#files) | Client cache path |
| `GUST_ZIG` | `zig` | Zig binary path or name |
| `GUST_ZIG_SHIM` | `auto` | `auto`, `zig`, `go`, or absolute path to trusted shim |
| `GUST_TRACE` | off | `1` (readable) or `json` (Zig JSON events) |
| `GUST_CPP_SCAN_JOBS` | CPU count | Concurrent C/C++ dependency scans (1–1024) |
| `GUST_RUST_LOCAL_JOBS` | `GUST_LOCAL_JOBS` | Concurrent local `rustc` jobs in Cargo worker builds (1–1024) |
| `GUST_RUST_SCAN_JOBS` | `GUST_RUST_LOCAL_JOBS` | Concurrent Rust dependency scans (1–1024) |
| `GUST_RUST_LOCAL_PACKAGES` | none | Comma-separated Cargo package names forced local (e.g., macros needing private inputs) |
| `GUST_RUSTC` | saved `rustc` | Absolute `rustc` path passed to Cargo on local and distributed routes |
| `GUST_DISTCC` | off | `sortie` routes C/C++ misses to [distcc over Sortie](../cookbook/distcc.md) |
| `GUST_DISTCCD` | `distccd` | Absolute `distccd` path on workers |

Gust respects wrapped-tool settings (`DISTCC_HOSTS`, `CCACHE_PREFIX`, `RUSTC_WRAPPER`, `ZIG_GLOBAL_CACHE_DIR`; see [traditional.md](../cookbook/traditional.md)). Never set `GUST_INTERNAL_*` variables. See [development.md](../cookbook/development.md#test-settings) for build/test variables.

Make, Ninja, and CMake use workers when `-j` exceeds local CPUs or `GUST_ROUTE=remote` (otherwise installed `ccache`/`sccache`). `gust makepkg` always enables the worker route since package config sets `-j`.

In `auto` mode, Cargo uses workers only when `-j` or `CARGO_BUILD_JOBS` exceeds local CPUs (`build.jobs` in Cargo config is not read); otherwise it uses installed `sccache`. Gust still caps local concurrency and overtakes any remote job held >1 min while the client is idle. Rust builds open up to four on-demand Sortie connections per worker (sharing cache, compile capacity, and `GUST_WORKER_SLOTS`), retained for `GUST_KEEPALIVE`.

`gust workers set --rustc=/abs/path/to/rustc NAME...` saves a `rustc` path (`GUST_RUSTC` overrides per call); Gust passes it as `RUSTC` even with `--local`, `--no-cache`, or `GUST_ROUTE=local`. Explicit Cargo choices take precedence: `RUSTC`, `CARGO_BUILD_RUSTC`, `RUSTUP_TOOLCHAIN`, leading `+toolchain`, Cargo config compiler keys, `--config`/`-C`, and configs with includes/escapes/unreadable files (implicit rustup overrides and `rust-toolchain.toml` are not inspected; pass `+toolchain` explicitly).

## Worker file

Written by `gust workers set` (without `--rustc`, clears saved compiler) and emptied by `gust workers clear`:

```json
{
  "workers": ["gust-1", "gust-2"],
  "via": "buildhost",
  "sortie": "go/bin/sortie",
  "rustc": "/absolute/path/to/rustc",
  "slots": 0
}
```

Optional `provider` matches `GUST_PROVIDER` (when omitted, Sortie sessions must start with `gust-`; other providers accept host/pod names; duplicates, unsafe names, and shell syntax are rejected). Optional `slots` matches `GUST_WORKER_SLOTS` (env overrides).

## Files

| Linux path | Contents |
| --- | --- |
| `~/.config/gust/workers.json` | Enrolled workers |
| `~/.cache/gust/actions` | Successful action records |
| `~/.cache/gust/blobs` | SHA-256 verified outputs |
| `~/.cache/gust/shims` | Hash-keyed compiler shims |
| `~/.cache/gust/support` | Zig helper sources and memoized toolchain startup data |
| `~/.cache/gust/tmp` | Temporary files |

Linux honors `XDG_CONFIG_HOME`/`XDG_CACHE_HOME`; macOS uses `~/Library/Application Support` and `~/Library/Caches`. Kept-session sockets live in `$XDG_RUNTIME_DIR/gust` (or `$TMPDIR/gust-UID`). Per-project `gust` notes inside Zig's cache directory are safe to delete. Workers store their binary, toolchains, and cache under `~/.cache/gust/worker`; gateways store only the [relay](../decisions/0005-relay.md) binary there. Cache has no automatic size limit—use [`gust cache`](cli.md#cache-maintenance).
