---
kind: contract
topic: command line
audience: users, operators
---

# Command line

Place Gust options before the tool. Arguments after the tool name belong to that tool. Diagnostics from Gust go to stderr. The child controls stdout and the final status.

| Command | Behavior |
| --- | --- |
| `gust zig build` | Run the local build graph and cache eligible compiler steps |
| `gust zig build test` | Compile test executables and let the local runner execute them |
| `gust zig build-exe`, `build-lib`, `build-obj` | Build a standalone artifact, honoring explicit output paths |
| `gust zig test`, `gust zig run` | Cache compilation and run the result locally |
| `gust zig version`, `env`, `fmt` and other commands | Pass directly to Zig |
| `gust make`, `gust ninja` | Intercept C and C++ compiler names resolved on the build's search path and [use enrolled workers](../cookbook/traditional.md#workers-for-c-and-c) |
| `gust makepkg` | [Build an Arch Linux package](../cookbook/traditional.md#arch-linux-packages) with the same compilers |
| `gust cmake` | [Configure a durable CMake launcher](../cookbook/traditional.md#cmake) or use a configured tree with `--build` |
| `gust cc`, `c++`, `gcc`, `g++`, `clang`, `clang++` | [Select installed ccache, distcc or sccache wrappers](../cookbook/traditional.md) |
| `gust cosmocc`, `cosmoc++`, `unknown-unknown-cosmo-cc`, `unknown-unknown-cosmo-c++`, `x86_64-unknown-cosmo-cc`, `x86_64-unknown-cosmo-c++`, `aarch64-unknown-cosmo-cc`, `aarch64-unknown-cosmo-c++` | [Cache Cosmopolitan multi-architecture and cross compilations](../cookbook/traditional.md#cosmopolitan-cosmocc) in Gust's verified local store |
| `gust cargo`, `gust rustc` | [Use enrolled workers for eligible Cargo actions or sccache for local builds](../cookbook/traditional.md#cargo-and-rustc), preserving explicit Cargo settings |
| `gust rebrew` | [Run installed Rebrew](../cookbook/traditional.md#rebrew) with its original arguments and environment |
| `gust reprotest` | [Wrap local `reprotest` builds](../cookbook/reproducible-builds.md#running-with-reprotest-and-diffoscope) for Zig, C, C++ and Rust while preserving all variations (non-`null` virtual servers pass through) |
| `gust sh`, `bash`, `zsh`, `fish` and other shells | Run the shell normally with automatic Gust shims for installed tools |
| `gust workers set`, `list`, `check`, `disconnect`, `clear` | Manage trusted workers: [Sortie sessions](../cookbook/sortie.md) or [other machines](../cookbook/providers.md). `set` accepts `--rustc=/absolute/path/to/rustc`. `list` and `check` show the saved compiler and accept `--json` |
| `gust cache` | [Show, verify, prune or clear the local cache](#cache-maintenance) |
| `gust doctor` | [Check the installation](#installation-check) without contacting a worker |
| `gust completion bash`, `zsh`, `fish` | [Print a completion script](#shell-completion) |
| `gust update` | [Check for, install or roll back a release](../cookbook/update.md) |
| `gust schema` | [Describe every command as JSON](#for-scripts-and-agents) |
| `gust version` | Show the Gust version and source revision. `--json` adds the platform, Go version and kind of build |
| `gust help`, `--help`, `-h` | Show the command summary. `gust help cache` shows the page for one of Gust's own commands |

The [configuration reference](configuration.md) lists precedence, defaults and file locations.

| Setting | Meaning |
| --- | --- |
| `--trace`, `-v`, `GUST_TRACE=1` | Report action keys, destinations, durations and totals |
| `--trace=json` | Emit Zig and direct C, C++, Rust and Cosmopolitan action events on stderr. Zig also emits a summary. Use `--trace` for wrapper selection |

| `GUST_ZIG_SHIM` | Use the embedded shim by default. Set `go` for the Go fallback or an absolute path to a trusted test executable |
| `--workers=NAMES`, `GUST_WORKERS` | Replace saved workers with a comma-separated list or `off`. Supply gateway and executable overrides again if needed |
| `GUST_PROVIDER` | Reach workers with `sortie`, `ssh` or [your own command](../cookbook/providers.md) |
| `--via=HOST`, `GUST_VIA` | SSH host that reaches the workers |
| `GUST_SORTIE`, `GUST_WORKER_BIN` | Paths to the Sortie CLI on the gateway and a matching Linux amd64 Gust binary on the client |
| `GUST_ROUTE` | Where Zig, C, C++ and Cargo jobs compile with workers enrolled. Use `auto`, `remote` or `local` |
| `GUST_RUSTC` | Override the saved Rust compiler with an absolute executable path for this Cargo invocation |
| `GUST_LOCAL_JOBS` | Limit for Zig compilers on the client while workers are enrolled |
| `GUST_KEEPALIVE` | How long an unused worker session stays open. `off` closes it with each build |
| `GUST_WORKER_SLOTS` | Override the maximum number of concurrent streams per enrolled worker. See [configuration](configuration.md#environment-variables) |
| `GUST_CONFIG` | Override the worker file under the user configuration directory |
| `GUST_DISTCC=sortie` | Use the [opt-in Sortie transport](../cookbook/distcc.md) when distcc is available and no distcc host or SSH setting is explicit |
| `GUST_DISTCCD` | Absolute path to a compatible distccd on each selected worker |
| `--local` | Disable automatic remote compilation. Explicit external wrappers keep their settings |
| `--no-cache` | Invoke the underlying tool directly. Its own cache still applies |
| `GUST_CACHE_DIR` | Override the `gust` directory under the OS user cache directory |
| `GUST_ZIG` | Select a Zig executable by path or command name |
| `SOURCE_DATE_EPOCH` | Validated per [reproducible-builds.org](../cookbook/reproducible-builds.md), keyed into `gust-zig-v4` actions, forwarded to local and remote Zig compilers (malformed values pass through to the compiler), and preserved for traditional tools |
| `BUILD_PATH_PREFIX_MAP` | Preserved verbatim for traditional build tools; never forwarded to remote Zig workers |

`--workers` and `--via` select Sortie sessions for Zig and Cargo. In a shell session (`gust bash`, `gust zsh`, and other shells listed in `/etc/shells` or common shell names), Gust prepends a temporary shim directory containing only the installed compilation tools listed above. Every other command runs directly from the original `PATH`. `--workers` and `--via` apply only to `zig` and `cargo` inside that shell; `--trace`, `--local` and `--no-cache` apply as expected. The optional distcc transport uses the saved enrollment or environment overrides. Other build drivers use their own cache configuration. Use `--trace` with those drivers to see the selected backend. A line ending in `[Zig shim]` comes from the embedded executable.

Each JSON line has an `event` field.

| Event | Meaning |
| --- | --- |
| `hit` | Restored from the client cache |
| `local` | Compiled on the client |
| `remote` | Completed by the named worker, from its cache when `cached` is true |
| `retry` | A worker failed. The same action continues on the client |
| `script` | `build.zig` itself was compiled on the client, or restored when `cached` is true. Not part of the totals |
| `unavailable` | The automatic route could not open the named worker, for the given `reason`. The build continues without it. If `worker` is `the relay`, each worker gets its own SSH connection instead |
| `pass` | The original compiler handles the request, for the given `reason` |
| `cache` | A cache entry was discarded or could not be saved, for the given `reason` |
| `summary` | Totals for the invocation |

The `key` identifies a compile action. A remote event carries `worker`, `cached`, `sent_bytes`, `received_bytes`, `wire_sent_bytes`, `wire_received_bytes` and `duration_ms`. Fields without a value may be missing. Compiler messages share stderr, so parse only lines that begin with `{`. `sent_bytes` and `received_bytes` cover uncompressed content, while `wire_sent_bytes` and `wire_received_bytes` record actual bytes transferred over the worker stream. Only `remote` with `cached=true` denotes a worker-side hit. The `summary` event totals hits on the client, local compilations, remote submissions and pass-throughs.

For remote GCC actions, `input_bytes` and `output_bytes` sum the sizes of all files in the action and result manifests, including headers already available to the worker. A header used by two actions counts once for each action. These fields exclude compiler setup and protocol messages. See [kernel wire measurements](../reports/wire.md#kernel-build) for how to count the complete streams.

For Rebrew, `--trace=json` writes a `rebrew_delegate` event with a `reason` when the command delegates in place. The experimental `GUST_REBREW=sortie` route reports `rebrew_start` with `inflight` when it starts a worker request, `rebrew_remote` for an admitted worker result and `rebrew_fallback` when its worker fails. These events include `worker`. `--trace` writes routing decisions as text. Rebrew writes its own diagnostics to the same stderr stream.

## Eligibility

Tested with Zig 0.17.1 and 0.16.0. A `hit` restores a previous successful action. A `local` line means Gust drove the local compiler. A `pass` line gives the reason Gust returned the original request to Zig.

Pure Zig files, declared modules, generated Zig sources inside the project, fetched packages in `zig-pkg`, and literal imports and embedded files are eligible. On Linux clients, so are programs that compile C, C++ or assembler files, link the C library or link system libraries. Those always [compile on the client](../designs/zig-c-code.md). Computed paths, symlinks, Zig files outside the project, `@cImport`, `translate-c` and unsupported flags stay with the original tool. Watching, incremental and interactive build-server modes use ordinary Zig. When a compiler reply cannot be verified, Gust reruns the original command so the normal error is visible.

Gust keeps compiled output in the user's cache. Assume debug binaries can contain paths and data embedded by your build. The cache has no automatic size limit. Use [`gust cache prune`](#cache-maintenance) to set one yourself.

## For scripts and agents

`gust schema` lists every command with its options, effect, output fields and errors. It needs no configuration or network. Add a name to see one command or group.

```sh
gust schema cache prune
```

Gust's own commands accept `--json` and then print one object on stdout. If a command fails, the last line of stderr is an error object, even when the arguments were wrong.

```json
{"error":{"exit_code":2,"hint":"Did you mean \"check\"?","kind":"usage","message":"unknown workers command \"chekc\"","retryable":false}}
```

| Kind | Exit status | Trying again can help | Meaning |
| --- | --- | --- | --- |
| `usage` | 2 | No | Wrong command, option or value |
| `config` | 2 | No | A setting or the worker file is invalid |
| `not_found` | 1 | No | A required program, file or release does not exist |
| `network` | 1 | Yes | A worker or GitHub could not be reached |
| `verification` | 1 | No | A checksum, version or toolchain did not match |
| `busy` | 1 | Yes | Another process holds a lock |
| `internal` | 1 | No | Any other failure |

Exit status 1 **without** an error object means that the command worked and found a problem, such as a failed worker or a damaged cache entry. The result on stdout has the details.

**Build commands are different.** Their arguments, output and exit status belong to the build tool. Use `--trace=json` to follow a Zig build.

## Worker status

`gust workers list` shows your workers without contacting them.

| Status | Meaning |
| --- | --- |
| `open` | A verified session is waiting for the next build |
| `in use` | A build is using the session |
| `closed` | The next build has to open one |

`gust workers check` connects to each worker, compares its Zig with yours and leaves the session open. A worker is `ready` or `failed`, and the last column gives the reason. The exit status is 1 if any worker failed.

With `--json`, both print one object with `via` and a `workers` list. Each entry has `name`, `status` and `detail`. A check adds `zig` and `toolchain`.

## Cache maintenance

Show the location and size of the client cache.

```sh
gust cache
```

Keep the most recently used results, up to a total size.

```sh
gust cache prune --max-size 10G
```

| Command | Effect | Exit status |
| --- | --- | --- |
| `gust cache stats` | Report the location, results, files and size. This is the default | 0 |
| `gust cache verify` | Hash every file, check every record and remove damaged entries | 1 if it found damage |
| `gust cache prune --max-size SIZE` | Remove the least recently used results above the size | 0 |
| `gust cache clear` | Remove every result | 0 |

Sizes are bytes, or a number followed by `K`, `M`, `G` or `T`. Add `--json` for `path`, `actions`, `blobs` and `bytes`. Verification adds `damaged`. Pruning and clearing add `removed_bytes`. Both accept `--dry-run`, which reports what they would remove and changes nothing.

These commands are safe while builds run. A build that loses an entry compiles it again. Pruning leaves files written during the last hour, because a running build may still need them, so the size can stay above the limit for that long. Gust records the last use of a result once a day. The caches on workers, and those of ccache, sccache and Zig, are separate.

## Installation check

```sh
gust doctor
```

Each line is `ok`, `info` or `problem`. A missing optional tool is `info`. A problem comes with a suggested fix and sets exit status 1. With `--json`, the result contains `version`, `revision`, `platform`, `healthy` and a `checks` list with `name`, `status`, `detail` and `fix`. The command runs `zig version` and opens no connection. Use `gust workers check` to test the workers themselves.

## Shell completion

For Bash, add this line to `~/.bashrc`.

```sh
source <(gust completion bash)
```

For Zsh, add this line to `~/.zshrc` after `compinit`.

```sh
source <(gust completion zsh)
```

For Fish, save the script once.

```sh
gust completion fish > ~/.config/fish/completions/gust.fish
```

After a tool name such as `make`, completion continues with that tool's own suggestions where the shell supports it.

## Direct outputs

For a direct compile, Gust restores the main file and its companions together.
On Windows targets, a debug executable gets its matching `.pdb`. A DLL can
also have an import library. For example, building `demo.zig` with
`-femit-bin=out/renamed.dll` can produce `out/renamed.dll`, `out/renamed.pdb`
and `out/demo.lib`. Intermediate objects stay in the compiler cache. Gust
defers to Zig for unfamiliar output sets, destinations outside the project,
symlinks and special files.
