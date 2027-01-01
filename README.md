<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="gust" width="300">
  </picture>
</p>

<p align="center">
  <em>Give Us Spare Threads. Prefix <code>zig build</code> with <code>gust</code>: previously compiled outputs
  restore in milliseconds, and new compilations overflow to idle CPUs on your other machines.</em>
</p>

<p align="center">
  <a href="https://github.com/ywy50/gust/actions/workflows/release.yml"><img alt="CI" src="https://github.com/ywy50/gust/actions/workflows/release.yml/badge.svg?branch=main"></a>
  <a href="https://github.com/ywy50/gust/releases/latest"><img alt="latest release" src="https://img.shields.io/github/v/release/ywy50/gust?color=0d9488"></a>
  <img alt="Zig 0.16 and 0.17" src="https://img.shields.io/badge/zig-0.16%20%7C%200.17-f7a41d?logo=zig&logoColor=white">
  <img alt="platform: Linux, macOS" src="https://img.shields.io/badge/platform-linux%20%7C%20macOS-lightgrey">
</p>

<p align="center">
  <img src="docs/assets/demo.svg" width="720" alt="Building the zstd package again after deleting its cache takes 2.47 seconds with zig build and 0.13 seconds with gust zig build.">
</p>

Zig keeps its cache inside each project folder, so a new worktree, clean checkout, or fresh CI job recompiles unchanged code—and new builds run solely on your local machine while other machines sit idle.

Gust brings ccache and distcc semantics to Zig:

- **Shared verified cache.** One cache serves all projects: the [example](examples/zig) builds in a fresh folder in 61 ms instead of 765 ms.
- **Overflow distribution.** When local CPUs are busy, extra compilations run on enrolled machines over [Sortie](https://github.com/maci0/sortie), SSH, or containers.
- **Zero project changes.** `build.zig`, flags, diagnostics, and exit codes stay untouched; unverifiable calls pass through to the original compiler.
- **Strict verification.** Cached outputs reuse only when compiler, flags, and every dependency (including C headers and system libraries) match.

Gust also wires Cargo, Make, CMake, and Ninja to [installed cache tools and workers](#other-build-tools).

## Quick start

Install the latest release (checksum-verified):

```sh
curl -fsSL https://raw.githubusercontent.com/ywy50/gust/main/scripts/release-install.sh | bash
export PATH="$HOME/.local/bin:$PATH"
```

Prefix your normal Zig build:

```sh
gust zig build
```

Clear Zig's cache and rebuild with `--trace` to verify `hit` events:

```sh
rm -rf .zig-cache zig-out
gust --trace zig build
```

## When it helps

| Scenario | Without Gust | With Gust |
| --- | --- | --- |
| Open another worktree or checkout | Recompiles everything | Restores all Zig outputs |
| Clean project / delete `.zig-cache` | Recompiles everything | Restores all outputs |
| Fresh CI machines | Recompiles everything | Restores from [the cache folder](docs/contracts/configuration.md#files) if persisted |
| Many programs on a small host | Queues on local CPUs | Overflows to workers |
| Edit one file in a single large binary | Recompiles that binary | Recompiles that binary. Gust cannot split one compilation across workers. |

Measured on a 32-thread workstation with unchanged source:

| Build | Zig alone | With Gust |
| --- | ---: | ---: |
| C library [zstd](docs/reports/zig-c-code.md) (Zig package) after clean | 2,473 ms | **129 ms** |
| [Example](docs/reports/warm-builds.md) after clean | 748 ms | **59 ms** |
| [64 objects](docs/reports/warm-builds.md), already built | 96.4 ms | **26.9 ms** |

First (cold) builds still compile everything and add cache scan/store overhead ([8–28%](docs/reports/zig-c-code.md#results) on measured C packages).

## How it works

```mermaid
flowchart LR
    accTitle: One Zig build, three ways to get a compiled artifact
    accDescr: Zig sends compile requests through Gust. Verified cache hits restore locally. Misses compile locally or overflow to enrolled workers. Tests and programs run on the client.
    Build([gust zig build]) -->|Compile request to Gust| Cache{Verified cache hit?}
    Cache -->|Yes| Restore[Restore cached artifact]
    Cache -->|Miss and local capacity| Local[Compile on this machine]
    Cache -->|Miss and overflow| Remote[Compile on an enrolled worker]
    Restore --> Output([Zig receives the artifact<br/>Tests and programs run locally])
    Local --> Output
    Remote -->|Verified output| Output

    classDef control fill:#e0f2fe,stroke:#0369a1,color:#0c4a6e,stroke-width:2px;
    classDef verified fill:#ccfbf1,stroke:#0f766e,color:#134e4a,stroke-width:2px;
    classDef worker fill:#ffedd5,stroke:#b45309,color:#78350f,stroke-width:2px;
    class Build,Local control;
    class Cache,Restore,Output verified;
    class Remote worker;
```

1. Zig runs the build and invokes Gust's shim for programs, libraries, tests and [eligible C header translations](docs/designs/zig-c-code.md#translate-c-headers).
2. Gust resolves all dependencies and checks the cache.
3. On a hit, Gust returns the verified output to Zig.
4. On a miss, local CPUs compile first; overflow jobs go to enrolled workers.

See [build architecture](docs/architecture/build.md) for details.

## Use your other machines

Any Linux x86-64 host reachable via a command can serve as a worker. Enroll workers once:

[Sortie](https://github.com/maci0/sortie) sessions (default, prefixed `gust-`):

```sh
gust workers set gust-1 gust-2
```

Passwordless SSH hosts:

```sh
GUST_PROVIDER=ssh gust workers set office-1 office-2
```

Custom command (e.g., running Docker container `builder`):

```sh
GUST_PROVIDER='docker exec -i {name} sh -c {script}' gust workers set builder
```

Verify connectivity, then build normally:

```sh
gust workers check
gust zig build
```

Local CPUs run first so builds that fit locally [skip network latency](docs/reports/routing.md). Slow or failed remote jobs fall back locally; Gust never starts or stops machines.

> [!IMPORTANT]
> Workers receive source inputs and return executable code run locally. Enroll only trusted machines; see [trust and privacy](docs/architecture/trust.md).

See [Sortie setup](docs/cookbook/sortie.md) and [other providers](docs/cookbook/providers.md).

## Other build tools

Gust detects installed tools without changing your project. For C and C++, it can use a local cache, send cache misses to configured `distcc` hosts, or use the original compiler. [How Gust chooses a backend](docs/cookbook/traditional.md#c-and-c-backend-selection).

| Project | Command | How Gust handles compilation |
| --- | --- | --- |
| **Cargo** | `gust cargo build` | Uses installed `sccache` or [Gust's Rust cache and workers](docs/cookbook/traditional.md#cargo-and-rustc). |
| **Make** | `gust make -j8` | Routes compiler names on `PATH` through `ccache`, `distcc` or `sccache`. Preserves Make's job limits. |
| **CMake** | `gust cmake -S . -B build`<br>`gust cmake --build build` | Configures a [compiler launcher](docs/cookbook/traditional.md#cmake) for `ccache`, `distcc` or `sccache`. Explicit launchers take precedence. |
| **Ninja** | `gust ninja` | Routes compiler names through `ccache`, `distcc` or `sccache`. Absolute compiler paths bypass the aliases. |
| **Arch Linux packages** | `gust makepkg` | Respects `makepkg`'s [`BUILDENV` settings](docs/cookbook/traditional.md#arch-linux-packages) when selecting `ccache`, `distcc` or `sccache`. Packaging stays local. |
| **Cosmopolitan** | `gust cosmocc -c main.c` | [Gust's local cache](docs/cookbook/traditional.md#cosmopolitan-cosmocc) stores both architecture outputs together, including builds through Make, Ninja and CMake. |

Rust, C, and C++ also overflow to workers when `-j` exceeds local CPUs:

```sh
gust cargo build -j 32
gust make -j 32
```

Gust then uses its own cache: 32 Rust crates rebuilt cleanly in [0.8 s vs 32 s](docs/reports/rust-rebuilds.md), and thousands of gRPC, OpenCV, and LLVM units [compiled on workers](docs/reports/cpp-workers.md). Requires Linux x86-64 on both sides and [Bubblewrap](https://github.com/containers/bubblewrap) on workers (no remote compiler needed) for [rustc](docs/cookbook/traditional.md#cargo-and-rustc) and [GCC](docs/cookbook/traditional.md#workers-for-c-and-c). Other C compilers can use [distcc over Sortie](docs/cookbook/distcc.md).

Wrap an entire interactive session with `gust bash` or `gust zsh`.

## Everyday commands

| Command | Action |
| --- | --- |
| `gust --trace …` | Log every cache and worker decision |
| `gust --local …` | Compile locally only |
| `gust --no-cache …` | Bypass Gust and run the original tool |
| `gust doctor` | Check installation and suggest fixes |
| `gust workers list` | List enrolled workers |
| `gust cache` | Inspect, verify, prune, or clear local cache |
| `gust cache stats --worker gust-1` | [Inspect an enrolled worker and preview cleanup](docs/cookbook/sortie.md#manage-worker-storage) |
| `gust update` or `gust upgrade` | Install latest release (`--check` to inspect only) |
| `gust completion fish` | Print [shell completion](docs/contracts/cli.md#shell-completion) (Bash, Zsh, Fish) |
| `gust --help` | List all commands and settings |

## Compatibility

| Feature | Linux x86-64 | Linux ARM64 | macOS 13+ |
| --- | :---: | :---: | :---: |
| Local builds and cache | ✓ | ✓ | ✓ |
| Cache C code in Zig projects | ✓ | ✓ | |
| Dispatch Zig, Rust, C, C++ to workers | ✓ | | |
| Act as a worker | ✓ | | |

Tested on **Zig 0.17.1 and 0.16.0**. Other 0.16/0.17 releases are accepted and other versions pass through uncached. Cross-compilation works locally and on workers, including [selected stripped C objects](docs/designs/zig-workers.md#first-worker-route-for-zig-c-objects) for explicit Linux musl targets. Other Zig builds with C code compile locally and restore in the same directory because debug information can contain paths.

Full test suites run on Linux x86-64; other platforms run startup checks per release. Build from source with `make install` (Go 1.27.5).

## For agents

The [Gust skill](skills/gust/SKILL.md) teaches coding agents to run builds, parse JSON traces, and verify placement. Link it from a checkout:

```sh
make install-skill
```

`gust schema` outputs the full CLI schema as JSON.

## Learn more

| Topic | Reference |
| --- | --- |
| Check whether Gust supports my language or compiler | [Supported programming languages](docs/contracts/languages.md) |
| Fix a problem | [Troubleshooting](docs/cookbook/troubleshooting.md) |
| Look up a command or setting | [Command line](docs/contracts/cli.md) · [Configuration](docs/contracts/configuration.md) |
| See the CLI standards Gust draws on | [CLI Spec](https://clispec.dev/) · [Command Line Interface Guidelines](https://clig.dev/) |
| Update or go back to an older version | [Update guide](docs/cookbook/update.md) · [Releases](RELEASES.md) · [Changelog](CHANGELOG.md) |
| Build and verify reproducible outputs | [Reproducible builds](docs/cookbook/reproducible-builds.md) |
| See what is planned | [Roadmap](docs/roadmaps/plan.md) · [Designs](docs/INDEX.md#designs) |
| Work on Gust | [Contributing](CONTRIBUTING.md) · [AGENTS.md](AGENTS.md) · [Brief](docs/brief.md) |
| Report a security problem | [Security](SECURITY.md) |
| Browse everything | [Documentation index](docs/INDEX.md) · [Glossary](docs/glossary.md) |
