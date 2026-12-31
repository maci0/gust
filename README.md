<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="gust" width="300">
  </picture>
</p>

<p align="center">
  <em>Give Us Spare Threads. Put <code>gust</code> in front of <code>zig build</code>: what you compiled before
  comes back in milliseconds, and what is new can use the idle CPUs of your other machines.</em>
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

Zig keeps its build cache inside each project folder. Open a second worktree, clean the folder or start a fresh CI job, and it compiles everything again, although not a single file changed. When there really is something new to compile, your laptop does all of it alone while your other machines sit idle.

Gust fixes both. It is what ccache and distcc are for C, made for Zig:

- **Never compile the same thing twice.** Results live in one cache for all your projects. The [example](examples/zig) builds in a second folder in 61 ms instead of 765 ms.
- **Borrow other machines.** When your own CPUs are busy, further programs compile on machines you choose, over [Sortie](https://github.com/maci0/sortie), SSH or into a container.
- **Change nothing.** Your `build.zig`, flags, error messages and exit codes stay as they are. Anything Gust cannot verify goes to the normal compiler.
- **Trust the result.** A stored program is used only if the compiler, the options and every file it was built from are the same, down to C headers and system libraries.

It also connects Cargo, Make, CMake and Ninja projects to [the caches they already have](#other-build-tools).

## Quick start

Install the latest release. The script checks the download against its published checksum.

```sh
curl -fsSL https://raw.githubusercontent.com/ywy50/gust/main/scripts/release-install.sh | bash
export PATH="$HOME/.local/bin:$PATH"
```

In your Zig project, build as always, with one more word.

```sh
gust zig build
```

Now delete Zig's own cache and build again. The trace shows a `hit` for each program that did not have to be compiled.

```sh
rm -rf .zig-cache zig-out
gust --trace zig build
```

That is all. Everything below is detail.

## When it helps

| You… | Without Gust | With Gust |
| --- | --- | --- |
| open another worktree or checkout | Compiles everything | Restores everything written in Zig |
| clean the project or lose `.zig-cache` | Compiles everything | Restores everything |
| run CI on fresh machines | Compiles everything | Restores what is in [the cache folder](docs/contracts/configuration.md#files), if the job keeps it |
| build many programs on a small machine | Waits for its few CPUs | Sends the overflow to other machines |
| change one file in a big program | Compiles that program | The same. Gust cannot speed up a single compilation |

Measured on a 32-thread workstation, when nothing in the source changed:

| Build | Zig alone | With Gust |
| --- | ---: | ---: |
| The C library [zstd](docs/reports/zig-c-code.md), packaged for Zig, after a clean | 2,473 ms | **129 ms** |
| The [example](docs/reports/warm-builds.md) after a clean | 748 ms | **59 ms** |
| [64 objects](docs/reports/warm-builds.md), already built | 96.4 ms | **26.9 ms** |

The first build has to compile everything, and Gust adds the time to read and store it. For the C packages we measured, that was [8 to 28%](docs/reports/zig-c-code.md#results).

## How it works

```text
 your machine                                   your other machines
┌──────────────────────────────┐              ┌──────────────┐
│ zig build ─→ shim ─→ gust    │── overflow ─→│ machine 1    │
│                       │      │              ├──────────────┤
│               local cache    │←─ outputs ───│ machine 2    │
└──────────────────────────────┘              └──────────────┘
   tests and programs run here                  compile only
```

1. Zig runs your build as usual. For each program, library or test, it calls what it thinks is the compiler. That is Gust.
2. Gust finds every file the program depends on and looks for the same combination in its cache.
3. If it is there, Zig gets the stored result.
4. If not, your machine compiles it. If all its CPUs are busy, another machine does.

Zig never notices the difference, and neither do you. The [architecture page](docs/architecture/build.md) has the details.

## Use your other machines

Any Linux x86-64 machine can help if Gust can run a command on it. Name your machines once.

[Sortie](https://github.com/maci0/sortie) sessions are the default. Their names start with `gust-`.

```sh
gust workers set gust-1 gust-2
```

SSH hosts need a login that asks for no password.

```sh
GUST_PROVIDER=ssh gust workers set office-1 office-2
```

Containers and pods work through a command of your own. This one uses a running Docker container called `builder`.

```sh
GUST_PROVIDER='docker exec -i {name} sh -c {script}' gust workers set builder
```

Check the connection, then build as before.

```sh
gust workers check
gust zig build
```

Your machine always goes first, so a build that fits on it [does not wait for the network](docs/reports/routing.md). If one is slow or disappears, your machine compiles its job. Gust never starts or stops a machine.

> [!IMPORTANT]
> Workers receive the source files they compile, and the code they return runs on your computer. Enroll only machines you trust. See [what leaves your machine](docs/architecture/trust.md).

The guides cover [Sortie and gateways](docs/cookbook/sortie.md) and [other providers](docs/cookbook/providers.md).

## Other build tools

For these, Gust finds the cache programs you have installed and connects them, without changing the project.

| Your project | Run | What does the work |
| --- | --- | --- |
| **Cargo** | `gust cargo build` | sccache |
| **Make** | `gust make -j8` | ccache, distcc or sccache |
| **CMake** | `gust cmake -S . -B build`, then `gust cmake --build build` | The same |
| **Ninja** | `gust ninja` | The same |
| **Arch Linux packages** | `gust makepkg` | The same |
| **Cosmopolitan** | `gust cosmocc …`, or any of the above | Gust's own cache |

Rust, C and C++ can also compile on your other machines. Your machine goes first here too, so ask for more jobs than you have CPUs.

```sh
gust cargo build -j 32
gust make -j 32
```

Gust then uses its own cache instead: 32 Rust crates built again after a clean in [0.8 instead of 32 seconds](docs/reports/rust-rebuilds.md), and thousands of files of gRPC, OpenCV and LLVM [compiled on workers](docs/reports/cpp-workers.md). This needs Linux x86-64 on both sides and [Bubblewrap](https://github.com/containers/bubblewrap) on the workers, but no compiler there. It works with [rustc](docs/cookbook/traditional.md#cargo-and-rustc) and [GCC](docs/cookbook/traditional.md#workers-for-c-and-c). Other C compilers can [use Sortie workers through distcc](docs/cookbook/distcc.md).

To have all of this in every command of a session, start a shell with `gust bash` or `gust zsh`.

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
| Sends Zig, Rust, C and C++ work to workers | ✓ | | |
| Can be a worker | ✓ | | |

Gust is tested with **Zig 0.17.1 and 0.16.0** and accepts every 0.16 and 0.17 release. Any other version runs without the cache. Cross-compilation works, including on workers. Programs with C code compile only on your machine and are restored only in the same folder, because their debug information names it.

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
| Check whether Gust supports my language or compiler | [Supported programming languages](docs/contracts/languages.md) |
| Fix a problem | [Troubleshooting](docs/cookbook/troubleshooting.md) |
| Look up a command or setting | [Command line](docs/contracts/cli.md) · [Configuration](docs/contracts/configuration.md) |
| Update or go back to an older version | [Update guide](docs/cookbook/update.md) · [Releases](RELEASES.md) · [Changelog](CHANGELOG.md) |
| Build and verify reproducible outputs | [Reproducible builds](docs/cookbook/reproducible-builds.md) |
| See what is planned | [Roadmap](docs/roadmaps/plan.md) · [Designs](docs/INDEX.md#designs) |
| Work on Gust | [Contributing](CONTRIBUTING.md) · [AGENTS.md](AGENTS.md) · [Brief](docs/brief.md) |
| Report a security problem | [Security](SECURITY.md) |
| Browse everything | [Documentation index](docs/INDEX.md) · [Glossary](docs/glossary.md) |
