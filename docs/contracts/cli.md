---
kind: contract
topic: command line
audience: users, operators
---

# Command line

Place Gust options before the tool; arguments after the tool belong to that tool. Gust writes diagnostics to stderr; the child owns stdout and exit status.

| Command | Behavior |
| --- | --- |
| `gust zig build` | Run local build graph, caching eligible compiler steps |
| `gust zig build test` | Compile tests and run them locally |
| `gust zig build-exe`, `build-lib`, `build-obj` | Build standalone artifact, honoring explicit output paths |
| `gust zig test`, `gust zig run` | Cache compilation and run locally |
| `gust zig version`, `env`, `fmt`, others | Pass through to Zig |
| `gust make`, `gust ninja` | Intercept C/C++ compilers on `PATH` and [use enrolled workers](../cookbook/traditional.md#workers-for-c-and-c) |
| `gust makepkg` | [Build Arch Linux package](../cookbook/traditional.md#arch-linux-packages) with the same compilers |
| `gust cmake` | [Configure a durable CMake launcher](../cookbook/traditional.md#cmake) or run `--build` on a configured tree |
| `gust cc`, `c++`, `gcc`, `g++`, `clang`, `clang++` | [Select installed `ccache`, `distcc`, or `sccache` wrappers](../cookbook/traditional.md) |
| `gust cosmocc`, `cosmoc++`, `unknown-unknown-cosmo-cc`, `unknown-unknown-cosmo-c++`, `x86_64-unknown-cosmo-cc`, `x86_64-unknown-cosmo-c++`, `aarch64-unknown-cosmo-cc`, `aarch64-unknown-cosmo-c++` | [Cache Cosmopolitan fat/cross builds](../cookbook/traditional.md#cosmopolitan-cosmocc) in Gust's local store |
| `gust cargo`, `gust rustc` | [Use workers for eligible Cargo jobs or `sccache` locally](../cookbook/traditional.md#cargo-and-rustc), preserving explicit Cargo settings |
| `gust reprotest` | [Wrap local `reprotest` builds](../cookbook/reproducible-builds.md#running-with-reprotest-and-diffoscope) preserving all variations (non-`null` virtual servers pass through) |
| `gust sh`, `bash`, `zsh`, `fish`, other shells | Run shell with automatic Gust shims for installed tools |
| `gust workers set`, `list`, `check`, `disconnect`, `clear` | Manage trusted workers ([Sortie](../cookbook/sortie.md) or [other providers](../cookbook/providers.md)); `set` accepts `--rustc=/abs/path/to/rustc`; `list`/`check` show saved compiler and accept `--json` |
| `gust cache` | [Inspect, verify, prune, or clear local cache](#cache-maintenance) |
| `gust doctor` | [Check installation](#installation-check) offline |
| `gust completion bash`, `zsh`, `fish` | [Print shell completion](#shell-completion) |
| `gust update` | [Check, install, or roll back a release](../cookbook/update.md) |
| `gust schema` | [Describe every command as JSON](#for-scripts-and-agents) |
| `gust version` | Print version and revision (`--json` adds platform, Go version, build kind) |
| `gust help`, `--help`, `-h` | Show summary (`gust help <cmd>` shows one command) |

See [configuration.md](configuration.md) for precedence, defaults, and file paths.

| Setting | Meaning |
| --- | --- |
| `--trace`, `-v`, `GUST_TRACE=1` | Print action keys, destinations, durations, and totals |
| `--trace=json` | Emit Zig and direct C/C++/Rust/Cosmopolitan JSON events on stderr (Zig also emits `summary`); use `--trace` for wrapper selection |
| `GUST_ZIG_SHIM` | Embedded shim by default; `go` for Go fallback or absolute path to a trusted test shim |
| `--workers=NAMES`, `GUST_WORKERS` | Override saved workers with comma-separated list or `off` (resupply gateway/Sortie overrides if needed) |
| `GUST_PROVIDER` | `sortie`, `ssh`, or [custom command](../cookbook/providers.md) |
| `--via=HOST`, `GUST_VIA` | SSH gateway reaching workers |
| `GUST_SORTIE`, `GUST_WORKER_BIN` | Sortie CLI path on gateway; matching Linux amd64 Gust binary on client |
| `GUST_ROUTE` | Placement with enrolled workers (`auto`, `remote`, or `local`) |
| `GUST_RUSTC` | Override saved `rustc` path for this Cargo run |
| `GUST_LOCAL_JOBS` | Max concurrent local compilers while workers are enrolled |
| `GUST_KEEPALIVE` | Idle worker session timeout (`off` closes after each build) |
| `GUST_WORKER_SLOTS` | Max concurrent streams per worker ([configuration](configuration.md#environment-variables)) |
| `GUST_CONFIG` | Override worker file path |
| `GUST_DISTCC=sortie` | Opt-in [distcc Sortie transport](../cookbook/distcc.md) when `distcc` is installed and no explicit distcc host/SSH is set |
| `GUST_DISTCCD` | Absolute path to compatible `distccd` on workers |
| `--local` | Disable automatic remote compilation (explicit external wrappers keep settings) |
| `--no-cache` | Invoke underlying tool directly (its own cache still applies) |
| `GUST_CACHE_DIR` | Override OS user cache directory |
| `GUST_ZIG` | Zig executable path or name |
| `SOURCE_DATE_EPOCH` | Validated per [reproducible-builds.org](../cookbook/reproducible-builds.md), keyed in `gust-zig-v4`, forwarded to local/remote Zig (malformed values pass through), preserved for traditional tools |
| `BUILD_PATH_PREFIX_MAP` | Preserved verbatim for traditional tools; never forwarded to remote Zig workers |

`--workers` and `--via` target Zig and Cargo. Wrapped shells (`gust bash`, `gust zsh`, shells in `/etc/shells`, etc.) prepend a temporary shim dir for only the installed tools above; other commands run from original `PATH`. Inside wrapped shells, `--workers`/`--via` apply only to `zig` and `cargo`; `--trace`, `--local`, and `--no-cache` apply normally. Optional `distcc` uses saved enrollment or env overrides. Lines ending in `[Zig shim]` come from the embedded binary.

Each JSON trace line has an `event` field (filter stderr for lines starting with `{`):

| Event | Meaning |
| --- | --- |
| `hit` | Restored from client cache |
| `local` | Compiled on client |
| `remote` | Completed by `worker` (`cached: true` = worker cache hit) |
| `retry` | Worker failed; retrying locally |
| `script` | `build.zig` compiled locally (or restored if `cached: true`); excluded from totals |
| `unavailable` | Auto route could not open `worker` (`reason` explains); build continues (`worker: "the relay"` means fallback to per-worker SSH) |
| `pass` | Delegated to original compiler (`reason` explains) |
| `cache` | Cache entry discarded or not saved (`reason` explains) |
| `summary` | Build totals (client hits, local compiles, remote submissions, pass-throughs) |

`key` identifies the action. `remote` events include `worker`, `cached`, `sent_bytes`, `received_bytes` (uncompressed), `wire_sent_bytes`, `wire_received_bytes` (actual stream bytes), and `duration_ms` (empty fields omitted).

## Eligibility

Tested on Zig 0.17.1 and 0.16.0. `hit` = cache restore; `local` = Gust-driven local compile; `pass` = delegated to Zig with `reason`.

Eligible: pure Zig sources, declared modules, generated Zig sources in-project, `zig-pkg` packages, literal imports, `@embedFile`, and (on Linux clients, [local-only](../designs/zig-c-code.md)) C/C++/asm sources, libc, and system libraries. Pass-through: computed paths, symlinks, out-of-project Zig files, `@cImport`, `translate-c`, unsupported flags, and watch/incremental/interactive build-server modes. Unverifiable compiler replies rerun the original command so real diagnostics appear.

Cache entries may retain debug paths/data and have no automatic size cap; use [`gust cache prune`](#cache-maintenance).

## For scripts and agents

`gust schema [command...]` describes commands, options, effects, outputs, and errors as JSON offline:

```sh
gust schema cache prune
```

Gust management commands accept `--json` (one JSON object on stdout). On failure, the last line of stderr is an error object, even for usage errors:

```json
{"error":{"exit_code":2,"hint":"Did you mean \"check\"?","kind":"usage","message":"unknown workers command \"chekc\"","retryable":false}}
```

| Kind | Exit | Retryable | Meaning |
| --- | --- | --- | --- |
| `usage` | 2 | No | Invalid command, option, or value |
| `config` | 2 | No | Invalid setting or worker file |
| `not_found` | 1 | No | Missing binary, file, or release |
| `network` | 1 | Yes | Worker or GitHub unreachable |
| `verification` | 1 | No | Checksum, version, or toolchain mismatch |
| `busy` | 1 | Yes | Lock held by another process |
| `internal` | 1 | No | Any other failure |

Exit 1 **without** an error object means the command succeeded and found a problem (e.g., failed worker or corrupt cache entry), detailed on stdout. **Build commands** pass arguments, output, and exit status directly from the build tool; use `--trace=json` for Zig.

## Worker status

`gust workers list` inspects state offline:

| Status | Meaning |
| --- | --- |
| `open` | Verified session waiting for next build |
| `in use` | Active in a build |
| `closed` | Next build will open it |

`gust workers check` connects, compares Zig versions, leaves sessions open, prints `ready`/`failed` with detail, and exits 1 if any failed. `--json` outputs `via` and `workers` (`name`, `status`, `detail`; `check` adds `zig`, `toolchain`).

## Cache maintenance

```sh
gust cache
gust cache prune --max-size 10G
```

| Command | Effect | Exit |
| --- | --- | --- |
| `gust cache stats` | Show path, actions, blobs, size (default) | 0 |
| `gust cache verify` | Hash blobs, check records, delete corrupt entries | 1 if damaged |
| `gust cache prune --max-size SIZE` | Evict LRU entries above `SIZE` | 0 |
| `gust cache clear` | Delete all entries | 0 |

`SIZE` accepts bytes or `K`/`M`/`G`/`T`. `--json` outputs `path`, `actions`, `blobs`, `bytes` (plus `damaged` for `verify`, `removed_bytes` for `prune`/`clear`). `prune` and `clear` accept `--dry-run`.

Safe during active builds (evicted entries simply recompile). `prune` spares files written in the last hour so size may temporarily exceed the limit; access times update at most daily. Worker, `ccache`, `sccache`, and Zig caches are independent.

## Installation check

```sh
gust doctor
```

Reports `ok`, `info` (missing optional tools), or `problem` (with fix; exits 1). `--json` outputs `version`, `revision`, `platform`, `healthy`, and `checks` (`name`, `status`, `detail`, `fix`). Runs `zig version` locally without contacting workers; use `gust workers check` for workers.

## Shell completion

Bash (`~/.bashrc`), Zsh (`~/.zshrc` after `compinit`), and Fish:

```sh
source <(gust completion bash)
source <(gust completion zsh)
gust completion fish > ~/.config/fish/completions/gust.fish
```

Delegates completion after a wrapped tool name where the shell supports it.

## Direct outputs

Direct compiles restore primary outputs and companions together (e.g., Windows `.pdb` and DLL `.lib`: `-femit-bin=out/renamed.dll` from `demo.zig` restores `out/renamed.dll`, `out/renamed.pdb`, `out/demo.lib`). Intermediate objects stay in Zig's cache. Unfamiliar output sets, out-of-project paths, symlinks, and special files defer to Zig.
