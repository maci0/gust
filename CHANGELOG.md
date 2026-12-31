# Changelog

## Unreleased

### Added

- Run concurrent Zig jobs on each enrolled worker, all over one session per machine. Only the first job waits for the session to open. Limit compiles by worker CPU capacity, avoid duplicate shared uploads and set the number of jobs with `GUST_WORKER_SLOTS`.
- Build on SSH hosts, containers, pods and anything else that can run a command. Set `GUST_PROVIDER` to `ssh` or to [your own command](docs/cookbook/providers.md). Sortie stays the default.
- Choose a worker in the same time for any size of fleet. Machines a build does not need cost nothing, and a job whose machine cannot be opened tries the next one. SSH logins that a busy gateway refuses are tried again.
- Reach every worker behind a gateway over one SSH connection. Gust starts a [relay](docs/decisions/0005-relay.md) on the gateway, which carries all streams and keeps idle workers for the next build. If it cannot run there, each stream gets its own connection as before.
- Use enrolled Sortie workers to compile eligible Rust libraries on Linux x86-64 with the client's compiler. Keep Cargo's graph and build scripts local, send reachable crate inputs by hash and restore verified outputs and Cargo artifact messages from the client cache.
- Distribute Rust libraries that consume compatible proc macros linked on the client. Include package files and the workspace manifest as worker inputs.
- Distribute Rust libraries with compiler-reported package data and common native library search paths. Identify compiler probes in the trace.
- Link supported Rust executables on workers using the client's native linker files. Trace compressed transfer sizes, connection and runtime setup, scheduling, and compilation separately.
- Compile supported Cargo build scripts and proc macros on workers using the same verified linker inputs. Cargo still runs build scripts on the client.
- Explain Rust compiler or linker CPU mismatches once per Cargo build and compile the affected jobs locally.
- Use the selected Rust toolchain’s bundled LLD for supported GNU links when rustc selects it.
- Allow Rust sources and data reported by rustc under the Cargo workspace root.
- Save an optional Rust compiler with `gust workers set --rustc` and use it across Cargo routes. `GUST_RUSTC` overrides the saved path and Cargo compiler choices take precedence.
- Open up to four Sortie connections per Rust worker for concurrent transfers. Reuse idle connections and share blob uploads and compiler slots across them.

### Changed

- Remember Zig's environment, native CPU and build runner between builds on Linux, until something they depend on changes. Check the toolchain on several threads. A warm build graph fell from [15.5 to 8.9 ms](docs/reports/startup.md), and a warm object from 8.4 to 3.9 ms.
- Cache the compiled `build.zig` with Zig 0.17 on Linux. A cached build of the example in a new checkout or after deleting `.zig-cache` fell from about 620 to 60 ms.
- Leave correct Zig outputs in place instead of writing them again. A warm build of eight debug programs fell from [60.8 to 10.3 ms](docs/reports/outputs.md).
- Share the data of large cached outputs on Linux file systems that support it, such as Btrfs and XFS. Other file systems copy as before.

## 0.6.0 - 2026-12-31

### Added

- Describe every command as JSON with `gust schema`. With `--json`, failures print one error object with a kind, a hint and whether trying again can help.
- Suggest the right command after a typing mistake. Preview `gust cache prune` and `gust cache clear` with `--dry-run`. Read build details with `gust version --json`.
- Install with one command, without a checkout or a GitHub login. `gust update` reads the same public releases.
- Update an installed release with `gust update`. Check first with `--check`, select a version with `--version`, install verified local files with `--from`, and read the result with `--json`.
- Reuse verified Sortie sessions between builds. A repeated check of four live workers fell from about 4.4 to 0.26 seconds. Choose the idle time with `GUST_KEEPALIVE`, see open sessions with `gust workers list` and close them with `gust workers disconnect`.
- Read worker status as JSON with `gust workers list --json` and `gust workers check --json`.
- Check an installation with `gust doctor`, including suggested fixes and JSON output. It never contacts a worker.
- Show, verify, prune and clear the local cache with `gust cache`. Pruning removes the least recently used results and is safe during builds.
- Complete commands and options in Bash, Zsh and Fish with `gust completion`. Read a page for one command with `gust help cache`.
- Install the agent skill with `make install-skill`.
- Document the project brief, configuration, trust model, vocabulary, troubleshooting and development workflow. Tests reject undocumented commands, settings, trace events, Make targets and packages.
- Build the Rust compass example twice to see sccache reuse the shared library compilation.

### Changed

- With workers enrolled, Zig now compiles on the client first and sends only the overflow to workers. Workers connect in the background, and an idle client finishes what a slow worker still holds. A test build of 24 debug programs fell from [32.6 to 2.3 seconds](docs/reports/routing.md). Set `GUST_ROUTE=remote` to send every compilation to a worker as before, and `GUST_LOCAL_JOBS` to change the client's share.
- Read, hash and scan each Zig source once per build instead of once per compilation. With 300 shared sources, preparing each further compilation takes 1.4 instead of 7.3 ms.
- Scan Zig sources with SIMD on x86-64 processors that have AVX2, and with a lookup table elsewhere. Zig's standard library scans in [3 instead of 131 ms](docs/reports/scanner.md).
- Confine headless checks to a scope with memory and process limits, and stop anything they leave behind.
- Plan the coming releases as milestones, with Zig first. Add complete designs, research notes with sources, templates, an incident report, and cookbooks for performance, new Zig versions and documentation.
- Turn off agent memory for this project and run slow commands in the background.
- Start the native CPU query alongside `zig env`. A warm single-object build dropped from about 11.4 to 8.6 ms in [paired runs](docs/reports/native.md).
- Replace the installed executable atomically with `make install`, and refuse to overwrite a symlink or directory.
- Skip compression of Gust's Linux worker executable when the enrolled machines already hold the matching binary. Verify the executable again during an upload.
- Use Go 1.27.5 for development and release builds. Check the stable Go feed with `make go-latest`. Validate CPU baselines and the macOS 13 minimum in packaged binaries.

## 0.5.0 - 2026-12-31

### Added

- Opt in to C and C++ distribution with `GUST_DISTCC=sortie`. Use installed distcc over the enrolled Sortie sessions, with one stdio request per connection and ccache on the client.
- Verify C and C++ output, cache replay and header invalidation with real distcc. The same checker works offline and on enrolled workers.
- Reproduce Make and Cargo timings, paired worker startup checks and input validation experiments for future native C++ and Rust workers.
- Recheck a staged release against multiple Zig installations, installed caches and an optional live fleet with one command.

## 0.4.0 - 2026-12-31

### Added

- Use one embedded Zig shim for Zig, C, C++ and Rust. The Go launcher selects installed ccache, sccache or distcc tools and preserves explicit wrappers.
- Run `gust ninja`, `gust cmake` and `gust rustc`. Configure CMake through Gust once to include a persistent launcher for absolute compiler paths.
- Install from a local release directory with the same checksum checks as a download. Supply the directory and the exact tag with `scripts/release-install.sh --from`.

### Changed

- Queue the compiler identity while Sortie starts the worker. A cached Gust executable can validate it immediately, saving one round trip before the first job.

### Fixed

- Respect nested build settings and skip automatic sccache for explicitly incremental Cargo builds.
- Respect project-relative Zig library and cache paths, including cache paths with spaces.
- Discard remote replies if a local input changed during compilation or cache retrieval. Let Zig rebuild the edited source before installing an output.

## 0.3.0 - 2026-12-30

### Added

- Run Make, Cargo and C or C++ compilers through installed ccache, distcc or sccache tools. Preserve explicit project wrappers and pass through when no tool is available.
- Check recursive Make, direct compilation and Cargo builds headlessly. Verify actual cache hits with the optional installed-tools check.
- Compare all eight Go and Zig combinations for the shim, coordinator and worker. Verify cache behavior and compiled output independently of timing.

### Changed

- Prepare the build runner, check the host CPU and verify the toolchain in parallel. Each build still checks the current CPU and all applicable inputs.

## 0.2.0 - 2026-12-30

### Added

- Dispatch independent Zig compilations to trusted Sortie sessions. Verify the worker toolchain, send missing inputs only and retry a failed worker locally.
- Check only eligible Zig library trees during preflight. Reject partial input reports outside the fingerprint.
- Respect repeated target options and module boundaries. Recheck local inputs before recording any new compilation.
- Recover when a session disappears or a cached blob is damaged. Reuse healthy connections and compression buffers for later actions.
- Exercise real and simulated workers with the same headless fleet checks.
- Embed a native Zig compiler shim in the release executable. Length-prefixed messages and delivery acknowledgments make failed handoffs visible.

## 0.1.0 - 2026-12-30

### Added

- Run verification headlessly by default, with an explicit Gamescope headless mode for checks that require a compositor.
- Package four native binaries and checksums from tagged, tested commits.
- Wrap Zig 0.17.1 and 0.16.0 build graphs without modifying projects or compiler installations.
- Cache independent Zig compiler actions, including cross-compilation, generated modules and embedded files. Restore verified outputs after cleaning the Zig cache.
- Keep program and test execution local. Use `gust --trace zig build` to see cache hits, compilations and fallbacks.
- Preserve Windows debug symbols and import libraries on direct builds, including renamed executables and DLLs.
