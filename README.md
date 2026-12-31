# Gust · Give Us Spare Threads

## Quick start

Build Gust with Go 1.26 or newer. Run the four-target example twice with Zig 0.17.1 or 0.16.0 to see the cache work.

```sh
make build
export PATH="$PWD/bin:$PATH"
cd examples/zig
gust --trace zig build
gust --trace zig build
```

In your own Zig project, prefix your usual command with `gust`.

```sh
gust zig build test
```

Gust keeps your build graph on this machine. Each independent compiler invocation can reuse a cached result. Test binaries and programs run here, including on cache hits. No edits to `build.zig` or the installed compiler are required.

For remote builds, [enroll your Sortie workers once](docs/cookbook/sortie.md). Subsequent builds use the same commands.

In a Make project, Gust automatically uses available C and C++ wrappers. Configure `DISTCC_HOSTS` to use an existing distcc pool.

```sh
gust make -j8
```

In a Cargo project, Gust selects an installed sccache when the project has no explicit wrapper.

```sh
gust cargo build
```

For CMake, configure once through Gust so the generated build stores a compiler launcher.

```sh
gust cmake -S . -B build
gust cmake --build build
```

For a standalone Ninja project, keep your usual targets and options.

```sh
gust ninja
```

Releases embed one Zig shim for all supported tools. C, C++ and Rust projects need no Zig installation. Gust distributes Zig directly. C and C++ can [opt in to distcc over Sortie](docs/cookbook/distcc.md) with matching compilers and distccd on the workers. Cargo uses sccache's own backend.

| I want to… | Start here |
| --- | --- |
| Check what ran and why | [CLI and compatibility](docs/contracts/cli.md) |
| Use ccache, distcc or sccache | [Make, CMake, Ninja, Cargo and compiler wrappers](docs/cookbook/traditional.md) |
| Check native builds, cross targets and failures | [Verification guide](docs/cookbook/verification.md) |
| Build and verify reproducible outputs | [Reproducible builds](docs/cookbook/reproducible-builds.md) |
| Understand compiler interception and cache keys | [Architecture](docs/architecture/build.md) |
| See where Gust helps and where it costs time | [Real builds](docs/reports/shim.md) · [Go and Zig comparison](docs/reports/engines.md) · [Wire transfer](docs/reports/wire.md) |
| See what's shipped or planned | [Changelog](CHANGELOG.md) · [Roadmap](docs/roadmaps/plan.md) |
| Install a verified binary or prepare a tag | [Releases](RELEASES.md) |
| Find all guides and design decisions | [Documentation index](docs/INDEX.md) |
