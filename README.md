# Gust · Give Us Spare Threads

**Put `gust` in front of your build. Repeated work comes from a cache, and new Zig work can spread across your Sortie machines.**

## Quick start

Install the latest release. This verifies its checksum and needs only Bash and curl.

```sh
curl -fsSL https://raw.githubusercontent.com/ywy50/gust/main/scripts/release-install.sh | bash
export PATH="$HOME/.local/bin:$PATH"
```

Then build your own project the way you always do.

```sh
gust zig build
```

Run it again with a trace to see what came from the cache.

```sh
gust --trace zig build
```

There is nothing to change in `build.zig`. Everything below is detail. To build Gust from source instead, run `make install` in a checkout with Go 1.27.5.

## One prefix for every build

| Your project | Run | What Gust adds |
| --- | --- | --- |
| **Zig** | `gust zig build` | Its own verified cache and distribution to Sortie workers |
| **Make** | `gust make -j8` | Installed ccache, distcc or sccache |
| **CMake** | `gust cmake -S . -B build`, then `gust cmake --build build` | The same, through a persistent launcher |
| **Ninja** | `gust ninja` | The same |
| **Cargo** | `gust cargo build` | Eligible Rust libraries on enrolled workers, or installed sccache without workers |

Gust preserves compiler flags, error messages, exit codes and any wrapper you already configured. If it cannot cache something safely, the original compiler handles it.

Try the [Rust compass example](docs/cookbook/traditional.md#try-the-rust-example) to see sccache reuse a compilation after `cargo clean`.

## Use your spare machines

[Sortie](https://github.com/maci0/sortie) gives you remote machines. Gust turns the ones you choose into compiler workers. You enroll them once.

```sh
gust workers set gust-1 gust-2
gust workers check
```

After that, `gust zig build` uses them whenever your machine has more to compile than it has CPUs.

```text
 your machine                                  Sortie workers
┌──────────────────────────────┐              ┌──────────────┐
│ zig build ─→ shim ─→ gust    │── overflow ─→│ gust-1       │
│                       │      │              ├──────────────┤
│               local cache    │←─ outputs ───│ gust-2       │
└──────────────────────────────┘              └──────────────┘
   tests and programs run here                  compile only
```

- **The build stays in charge locally.** Only independent compilations travel.
- **A slow worker holds nothing up.** Your machine compiles first, and finishes what a worker still holds once it has nothing else to do. [Measurements](docs/reports/routing.md).
- **Connections stay warm.** Later builds reuse open sessions. On our test fleet a repeated check fell from [4.4 to 0.26 seconds](docs/reports/sessions.md).
- **A cache hit contacts nobody.**
- **Losing a worker is fine.** Its job is compiled locally.
- **Nothing is provisioned for you.** Gust uses only the `gust-` sessions you name.

Workers receive the source files they compile and return code that runs on your machine, so enroll only machines you trust. The [Sortie guide](docs/cookbook/sortie.md) covers launching sessions, gateways and matching toolchains. C and C++ can [use the same machines through distcc](docs/cookbook/distcc.md).

## How fast is it?

Both columns are fully cached builds with four parallel jobs on one workstation.

| Project | Zig alone | With Gust |
| --- | ---: | ---: |
| 64 objects | 97.7 ms | **45.6 ms** |
| 4 small executables | **13.8 ms** | 23.6 ms |

Gust pays a small fixed cost per build and saves time on every compiler call, so it helps most with many build steps. These figures predate later [startup improvements](docs/reports/native.md). The [full measurements](docs/reports/shim.md) include commands to reproduce them.

## For agents

The [Gust skill](skills/gust/SKILL.md) explains how to run builds, read JSON traces and prove where work ran. Link it into your agent's skill directory.

```sh
make install-skill
```

To work on Gust itself, start with [AGENTS.md](AGENTS.md) and [the brief](docs/brief.md).

## Everyday commands

| Command | Use it to |
| --- | --- |
| `gust --trace …` | See every cache and worker decision |
| `gust --local …` | Keep a build on this machine |
| `gust --no-cache …` | Run the original tool directly |
| `gust workers list` | Show enrolled workers |
| `gust doctor` | Check the installation and get fixes |
| `gust cache` | Show, verify or limit the local cache |
| `gust update --check` | Look for a newer release |
| `gust completion fish` | Set up [completion](docs/contracts/cli.md#shell-completion) for Bash, Zsh or Fish |
| `gust --help` | Show all commands and settings |

## Compatibility

Gust runs on Linux and macOS 13 or newer, on x86-64 and ARM64. It supports Zig 0.17.1 and 0.16.0. Remote Zig compilation currently needs a Linux x86-64 client and workers. It can cross-compile for other targets. Linux x86-64 is tested by running it. The other release binaries are cross-compiled and inspected.

## Learn more

| I want to… | Read |
| --- | --- |
| Fix a problem | [Troubleshooting](docs/cookbook/troubleshooting.md) |
| Look up a command or setting | [Command line](docs/contracts/cli.md) · [Configuration](docs/contracts/configuration.md) |
| Know what leaves my machine | [Trust and privacy](docs/architecture/trust.md) |
| Understand how it works | [Architecture](docs/architecture/build.md) · [Glossary](docs/glossary.md) |
| Update or roll back | [Update guide](docs/cookbook/update.md) · [Releases](RELEASES.md) |
| See what changed and what is next | [Changelog](CHANGELOG.md) · [Roadmap](docs/roadmaps/plan.md) · [Designs](docs/INDEX.md#designs) |
| Contribute or report a security problem | [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) |
| Browse everything | [Documentation index](docs/INDEX.md) |
