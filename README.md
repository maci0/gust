<p align="center">
  <img src="docs/assets/gust.svg" width="600" alt="Gust, Give Us Spare Threads. The first build of four Zig programs takes 1.04 seconds, the second takes 11 milliseconds.">
</p>

<p align="center">
  <b>Put <code>gust</code> in front of your build.</b><br>
  What was compiled before comes from a cache. What is new can use your other machines.
</p>

<p align="center">
  <a href="https://github.com/ywy50/gust/releases/latest">Latest release</a> ·
  <a href="#use-your-other-machines">Workers</a> ·
  <a href="docs/cookbook/troubleshooting.md">Troubleshooting</a> ·
  <a href="docs/INDEX.md">Documentation</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

## Quick start

Install the latest release. The script checks the download against its published checksum.

```sh
curl -fsSL https://raw.githubusercontent.com/ywy50/gust/main/scripts/release-install.sh | bash
export PATH="$HOME/.local/bin:$PATH"
```

Then build your Zig project the way you always do.

```sh
gust zig build
```

Run it again with a trace to see what came from the cache.

```sh
gust --trace zig build
```

Your `build.zig` stays as it is. Everything below is detail.

## One prefix for every build

| Your project | Run | What Gust adds |
| --- | --- | --- |
| **Zig** | `gust zig build` | Its own cache, and compilation on your other machines |
| **Cargo** | `gust cargo build` | sccache if installed, or [your other machines](#cargo) |
| **Make** | `gust make -j8` | ccache, distcc or sccache if installed |
| **CMake** | `gust cmake -S . -B build`, then `gust cmake --build build` | The same as for Make |
| **Ninja** | `gust ninja` | The same as for Make |

Zig needs nothing else. On Linux, its cache also covers Zig programs that contain C code or link system libraries. For the other tools, Gust finds the cache programs you have installed and connects them for you. Without one, the build runs as usual.

**Your build stays your build.** Compiler flags, error messages and exit codes are preserved, and so is any compiler wrapper you already configured. If Gust cannot cache something safely, the original compiler handles it.

## Use your other machines

Gust can compile on any Linux x86-64 machine where it can run a command. You name the machines once.

**[Sortie](https://github.com/maci0/sortie) sessions** are the default. Their names start with `gust-`.

```sh
gust workers set gust-1 gust-2
```

**SSH hosts** need a login that asks for no password.

```sh
GUST_PROVIDER=ssh gust workers set office-1 office-2
```

**Containers and pods** work through a command of your own. This one uses a running Docker container called `builder`.

```sh
GUST_PROVIDER='docker exec -i {name} sh -c {script}' gust workers set builder
```

Check the connection, then build as before.

```sh
gust workers check
gust zig build
```

```text
 your machine                                   your workers
┌──────────────────────────────┐              ┌──────────────┐
│ zig build ─→ shim ─→ gust    │── overflow ─→│ machine 1    │
│                       │      │              ├──────────────┤
│               local cache    │←─ outputs ───│ machine 2    │
└──────────────────────────────┘              └──────────────┘
   tests and programs run here                  compile only
```

- **Your machine goes first.** Workers get only what it has no free CPU for, so a build that fits on your machine never waits for the network. [Measurements](docs/reports/routing.md).
- **A slow or lost worker does not stop a build.** Your machine compiles the job instead.
- **Connections stay open between builds**, for ten minutes by default. Checking four machines again took [0.26 instead of 4.4 seconds](docs/reports/sessions.md).
- **A cache hit contacts no worker.**
- **Gust never starts or stops a machine.** It uses only the ones you name.

> [!IMPORTANT]
> Workers receive the source files they compile, and the code they return runs on your computer. Enroll only machines you trust. See [what leaves your machine](docs/architecture/trust.md).

The guides cover [Sortie and gateways](docs/cookbook/sortie.md), [other providers](docs/cookbook/providers.md), and [C and C++ on Sortie workers](docs/cookbook/distcc.md) through distcc.

### Cargo

Cargo starts one compiler per CPU, which your machine can run alone. Ask for more jobs to use the workers.

```sh
gust cargo build -j 32
```

This needs Linux x86-64 on both sides and [Bubblewrap](https://github.com/containers/bubblewrap) on the workers. The [Cargo guide](docs/cookbook/traditional.md#cargo-and-rustc) explains which crates can travel, and the [measurements](docs/reports/rust-routing.md) show when it pays off.

## How fast is it?

Median build times on a 32-thread workstation, when nothing in the source changed:

| Build | Zig alone | With Gust |
| --- | ---: | ---: |
| The [example](examples/zig) in a fresh checkout | 748 ms | **59 ms** |
| The C library [zstd](docs/reports/zig-c-code.md), packaged for Zig, in a fresh checkout | 2,473 ms | **129 ms** |
| 64 objects, already built | 96.4 ms | **26.9 ms** |
| 4 small programs, already built | 13.4 ms | **8.5 ms** |

New code compiles at the speed of your compiler, or faster if other machines take the overflow. See [how this was measured](docs/reports/warm-builds.md) and [when workers help](docs/reports/routing.md).

## Everyday commands

| Command | What it does |
| --- | --- |
| `gust --trace …` | Shows every cache and worker decision |
| `gust --local …` | Keeps a build on this machine |
| `gust --no-cache …` | Runs the original tool directly |
| `gust doctor` | Checks the installation and suggests fixes |
| `gust workers list` | Shows your workers |
| `gust cache` | Shows the size of the local cache. It can also be verified, pruned and cleared |
| `gust update` | Installs the newest release. Add `--check` to only look |
| `gust completion fish` | Prints [completion](docs/contracts/cli.md#shell-completion) for Bash, Zsh or Fish |
| `gust --help` | Lists all commands and settings |

## Compatibility

| | Linux x86-64 | Linux ARM64 | macOS 13 or newer |
| --- | :---: | :---: | :---: |
| Local builds and cache | ✓ | ✓ | ✓ |
| Caches C code in Zig projects | ✓ | ✓ | |
| Sends Zig and Rust work to workers | ✓ | | |
| Can be a worker | ✓ | | |

Gust is tested with **Zig 0.17.1 and 0.16.0** and accepts every 0.16 and 0.17 release. Any other version runs without the cache. Cross-compilation works, including on workers.

Linux x86-64 runs the full test suite. On the other platforms, each release is only checked to start.

To build Gust from source, run `make install` in a checkout with Go 1.27.5.

## For agents

The [Gust skill](skills/gust/SKILL.md) teaches a coding agent to run builds, read JSON traces and prove where work ran. From a checkout, link it into your agent's skill directory.

```sh
make install-skill
```

`gust schema` describes every command as JSON.

## Learn more

| I want to… | Read |
| --- | --- |
| Fix a problem | [Troubleshooting](docs/cookbook/troubleshooting.md) |
| Look up a command or setting | [Command line](docs/contracts/cli.md) · [Configuration](docs/contracts/configuration.md) |
| Understand how it works | [Architecture](docs/architecture/build.md) · [Glossary](docs/glossary.md) |
| Update or go back to an older version | [Update guide](docs/cookbook/update.md) · [Releases](RELEASES.md) |
| See what is planned | [Roadmap](docs/roadmaps/plan.md) · [Designs](docs/INDEX.md#designs) |
| Work on Gust | [Contributing](CONTRIBUTING.md) · [AGENTS.md](AGENTS.md) · [Brief](docs/brief.md) |
| Report a security problem | [Security](SECURITY.md) |
