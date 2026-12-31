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
| `gust make`, `gust ninja` | Intercept C and C++ compiler names resolved on the build's search path |
| `gust cmake` | [Configure a durable CMake launcher](../cookbook/traditional.md#cmake) or use a configured tree with `--build` |
| `gust cc`, `c++`, `gcc`, `g++`, `clang`, `clang++` | [Select installed ccache, distcc or sccache wrappers](../cookbook/traditional.md) |
| `gust cargo`, `gust rustc` | [Use sccache when eligible](../cookbook/traditional.md#cargo-and-rustc), preserving explicit Cargo settings |
| `gust reprotest` | [Wrap local `reprotest` builds](../cookbook/reproducible-builds.md#running-with-reprotest-and-diffoscope) for Zig, C, C++ and Rust while preserving all variations (non-`null` virtual servers pass through) |
| `gust workers set`, `list`, `check`, `clear` | [Manage trusted Sortie sessions](../cookbook/sortie.md) |
| `gust version` | Show the Gust version and source revision |

| Setting | Meaning |
| --- | --- |
| `--trace`, `-v`, `GUST_TRACE=1` | Report action keys, destinations, durations and totals |
| `--trace=json` | Emit one JSON object per Zig action and a summary on stderr. Use `--trace` for Make and Cargo |
| `GUST_ZIG_SHIM` | Use the embedded shim by default. Set `go` for the Go fallback or an absolute path to a trusted test executable |
| `--workers=NAMES`, `GUST_WORKERS` | Replace saved workers with a comma-separated list or `off`. Supply gateway and executable overrides again if needed |
| `--via=HOST`, `GUST_VIA` | SSH host running Sortie |
| `GUST_SORTIE`, `GUST_WORKER_BIN` | Paths to the Sortie CLI on the gateway and a matching Linux amd64 Gust binary on the client |
| `GUST_CONFIG` | Override the worker file under the user configuration directory |
| `GUST_DISTCC=sortie` | Use the [opt-in Sortie transport](../cookbook/distcc.md) when distcc is available and no distcc host or SSH setting is explicit |
| `GUST_DISTCCD` | Absolute path to a compatible distccd on each selected worker |
| `--local` | Disable automatic remote compilation. Explicit external wrappers keep their settings |
| `--no-cache` | Invoke the underlying tool directly. Its own cache still applies |
| `GUST_CACHE_DIR` | Override the `gust` directory under the OS user cache directory |
| `GUST_ZIG` | Select a Zig executable by path or command name |
| `SOURCE_DATE_EPOCH` | Validated per [reproducible-builds.org](../cookbook/reproducible-builds.md), keyed into `gust-zig-v4` actions, forwarded to local and remote Zig compilers (malformed values pass through to the compiler), and preserved for traditional tools |
| `BUILD_PATH_PREFIX_MAP` | Preserved verbatim for traditional build tools; never forwarded to remote Zig workers |

`--workers` and `--via` select Sortie sessions for Zig. The optional distcc transport uses the saved enrollment or environment overrides. Other build drivers use their own cache configuration. Use `--trace` with those drivers to see the selected backend. A line ending in `[Zig shim]` comes from the embedded executable.

JSON action events use `hit`, `local`, `remote`, `pass` or `retry`. The `key` identifies a compile action. A remote event carries `worker`, `cached`, `sent_bytes`, `received_bytes`, `wire_sent_bytes`, `wire_received_bytes` and `duration_ms`. `sent_bytes` and `received_bytes` cover uncompressed file content, while `wire_sent_bytes` and `wire_received_bytes` record actual bytes transferred over the worker stream (control frames, replies, deltas and payloads). Only `remote` with `cached=true` denotes a worker-side hit. The `summary` event totals hits on the client, local compilations, remote submissions and pass-throughs.

## Eligibility

Tested with Zig 0.17.1 and 0.16.0. A `hit` restores a previous successful action. A `local` line means Gust drove the local compiler. A `pass` line gives the reason Gust returned the original request to Zig.

Pure Zig files, declared modules, generated Zig sources inside the project and literal imports and embedded files are eligible. Computed paths, symlinks, external dependencies, C imports, native system libraries and unsupported flags stay with the original tool. Watching, incremental and interactive build-server modes use ordinary Zig. When a compiler reply cannot be verified, Gust reruns the original command so the normal error is visible.

Gust keeps compiled output in the user's cache. Assume debug binaries can contain paths and data embedded by your build. The cache has no automatic size limit yet.

## Direct outputs

For a direct compile, Gust restores the main file and its companions together.
On Windows targets, a debug executable gets its matching `.pdb`. A DLL can
also have an import library. For example, building `demo.zig` with
`-femit-bin=out/renamed.dll` can produce `out/renamed.dll`, `out/renamed.pdb`
and `out/demo.lib`. Intermediate objects stay in the compiler cache. Gust
defers to Zig for unfamiliar output sets, destinations outside the project,
symlinks and special files.
