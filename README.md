<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="gust" width="300">
  </picture>
</p>

<p align="center">
  <em>Give Us Spare Threads. Prefix <code>zig build</code> with <code>gust</code> to restore verified outputs
  in milliseconds and <a href="#how-distributed-compilation-works">distribute new compilations</a> to idle CPUs on your other machines.</em>
</p>

<p align="center">
  <a href="https://github.com/ywy50/gust/actions/workflows/release.yml"><img alt="CI" src="https://github.com/ywy50/gust/actions/workflows/release.yml/badge.svg?branch=main"></a>
  <a href="https://github.com/ywy50/gust/releases/latest"><img alt="latest release" src="https://img.shields.io/github/v/release/ywy50/gust?color=0d9488"></a>
  <img alt="Zig 0.16 and 0.17" src="https://img.shields.io/badge/zig-0.16%20%7C%200.17-f7a41d?logo=zig&logoColor=white">
  <img alt="platform: Linux, macOS" src="https://img.shields.io/badge/platform-linux%20%7C%20macOS-lightgrey">
</p>

## Quick start

Install the latest release with checksum verification.

```sh
curl -fsSL https://raw.githubusercontent.com/ywy50/gust/main/scripts/release-install.sh | bash
export PATH="$HOME/.local/bin:$PATH"
```

Prefix your normal Zig build.

```sh
gust zig build
```

Clear Zig's cache and rebuild with `--trace` to verify `hit` events.

```sh
rm -rf .zig-cache zig-out
gust --trace zig build
```

## When it helps

Zig's project cache lives in the project folder. A new worktree, clean checkout or fresh CI job can recompile unchanged code while other machines sit idle.

<p align="center">
  <img src="docs/assets/demo.svg" width="720" alt="Building the zstd package again after deleting its cache takes 2.47 seconds with zig build and 0.13 seconds with gust zig build.">
</p>

Gust brings ccache and distcc semantics to Zig.

- **Shared verified cache.** One cache serves all projects. The [example](examples/zig) builds in a fresh folder in 61 ms instead of 765 ms.
- **[Distributed compilation](#how-distributed-compilation-works).** When local CPUs are busy, extra compilations run on enrolled machines over [Sortie](https://github.com/maci0/sortie), SSH or containers.
- **Zero project changes.** `build.zig`, flags, diagnostics and exit codes stay untouched. Unverifiable calls pass through to the original compiler.
- **Strict verification.** Reuse requires a matching compiler, flags and every dependency, including C headers and system libraries.

Gust also wires Cargo, Make, CMake and Ninja to [installed cache tools and workers](#other-build-tools).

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
    Build([gust zig build]) --> Cache{Gust cache}
    Cache -->|Hit| Restore[Restore artifact]
    Cache -->|Miss| Local[CPU free<br/>Compile here]
    Cache -->|Miss| Remote[CPUs busy<br/>Use a worker]
    Restore --> Output([Verified artifact<br/>back to Zig])
    Local --> Output
    Remote --> Output

    classDef control fill:#e0f2fe,stroke:#0369a1,color:#0c4a6e,stroke-width:2px;
    classDef verified fill:#ccfbf1,stroke:#0f766e,color:#134e4a,stroke-width:2px;
    classDef worker fill:#ffedd5,stroke:#b45309,color:#78350f,stroke-width:2px;
    class Build,Local control;
    class Cache,Restore,Output verified;
    class Remote worker;
```

Zig runs the build and invokes Gust's shim for programs, libraries, tests and [eligible C header translations](docs/designs/zig-c-code.md#translate-c-headers). Gust checks each request's dependencies. A verified client hit needs no network. By default, local CPUs take misses first. Zig runs tests and programs on the client.

### How distributed compilation works

When your CPUs are busy, Gust can send independent Zig compilations to different [workers](#use-your-other-machines). Here's what happens to **one job**.

```mermaid
flowchart TD
    accTitle: How distributed compilation works
    accDescr: Your machine selects a worker. A cache hit skips source transfer and compilation. A miss fetches only missing inputs and runs Zig. Your machine verifies the result and runs tests locally.
    A([Your machine<br/>sends one job]) --> B[Worker checks its cache]
    B --> C["<b>Cache hit</b><br/>Verify stored<br/>output"]
    B --> D["<b>Cache miss</b><br/>Fetch files<br/>and run Zig"]
    C --> E([Your machine<br/>verifies output])
    D --> E
    classDef client fill:#e0f2fe,stroke:#0369a1,color:#0c4a6e,stroke-width:2px,font-size:18px;
    classDef worker fill:#ffedd5,stroke:#b45309,color:#78350f,stroke-width:2px,font-size:18px;
    classDef hit fill:#ccfbf1,stroke:#0f766e,color:#134e4a,stroke-width:2px,font-size:18px;
    class A,E client;
    class B,D worker;
    class C hit;
```

**What crosses the network?** Gust picks a worker based on load and the files it already has. After verifying the Zig toolchain, Gust sends the compiler flags, target and file hashes.

- **Cache hit** — the worker already has the result. No source files need uploading and Zig skips compilation.
- **Cache miss** — the worker asks for missing files by hash, checks them and compiles in a fresh directory.

Your machine downloads only the output bytes it needs, rechecks the inputs and restores the verified result. Tests and programs run on your machine.

If the connection drops, Gust tries another ready worker or compiles locally. If an input changed, Gust discards the result and lets Zig rebuild locally. [Follow the full exchange](docs/architecture/build.md#one-compilation-across-the-network).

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
