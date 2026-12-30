---
kind: contract
topic: command line
audience: users, operators
---

# Command line

Place Gust options before the tool. Arguments after `zig` belong to Zig. Diagnostics from Gust go to stderr. The child controls stdout and the final status.

| Command | Behavior |
| --- | --- |
| `gust zig build` | Run the local build graph and cache eligible compiler steps |
| `gust zig build test` | Compile test executables and let the local runner execute them |
| `gust zig build-exe`, `build-lib`, `build-obj` | Build a standalone artifact, honoring explicit output paths |
| `gust zig test`, `gust zig run` | Cache compilation and run the result locally |
| `gust zig version`, `env`, `fmt` and other commands | Pass directly to Zig |
| `gust version` | Show the Gust version and source revision |

| Setting | Meaning |
| --- | --- |
| `--trace`, `-v`, `GUST_TRACE=1` | Report action keys, destinations, durations and totals |
| `--local` | Keep all compilation on this computer |
| `--no-cache` | Invoke the underlying tool directly. Its own cache still applies |
| `GUST_CACHE_DIR` | Override the `gust` directory under the OS user cache directory |
| `GUST_ZIG` | Select a Zig executable by path or command name |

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
