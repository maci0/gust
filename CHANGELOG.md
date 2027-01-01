# Changelog

## Unreleased

### Changed

- Use explicitly configured worker slots in Zig's automatic build job budget. Explicit `-j` settings still take precedence.
- Let eligible CMake builds schedule work for the configured worker pool when the build leaves parallelism at its default.
- Feed configured C and C++ worker slots from ordinary top-level Make builds that leave parallelism at its default.

- Keep GCC worker builds eligible when a standalone documentation comment illustrates an assembler include. This changes the GCC action key to v3. Report input and output sizes for [kernel transfer checks](docs/reports/wire.md#kernel-build).

- Reuse up to 32 MiB of spare memory across worker transfers for file reads and delta reconstruction. See [full sender and receiver measurements](docs/reports/wire.md#bounded-buffer-reuse).
- Overlap independent verification work on large delta transfers while requiring both hashes to pass before publication. Use `wirebench --save-pairs` to reproduce [full transfer timings](docs/reports/wire.md#sender-and-receiver-together).
- Reuse a verified base index for sibling outputs and send up to 16 MiB of verified worker cache hits per request without a second disk read.
- Skip the delta index for localized edits and avoid whole-file compression when it cannot beat the patch. See [incremental output timings](docs/reports/wire.md#incremental-output-processing).
- Pass the experimental Rebrew worker socket to CMake builds for compatible compiler producers.
- Accept upstream Rebrew's draft compile-action protocol with bounded input snapshots, nonblocking worker selection and native fallback.

### Added

- Offer an experimental private compiler socket to compatible Rebrew builds using `GUST_REBREW=sortie`. Use matching Wine and MSVC installations on enrolled workers. Rebrew retains local compilation when an action or its result cannot be verified.

- Run installed Rebrew with [`gust rebrew`](docs/cookbook/traditional.md#rebrew), preserving its arguments, runner and sandbox.

## 0.9.0 - 2026-12-31

### Added

- Compile C and C++ with GCC on enrolled workers for `gust make`, `gust ninja` and `gust cmake`, on Linux x86-64. Workers need no compiler of their own. [gRPC, OpenCV and LLVM](docs/reports/cpp-workers.md) compile there, and all 596 sampled objects matched local builds.
- Send workers only what changed. After a small edit, transfers shrink by [96 to 99.9%](docs/reports/wire.md), and results you already have are not sent again. The first transfer of a new program gains little. Upgrading a worker's copy of Gust takes about a third of the data.
- Cache [Cosmopolitan](https://github.com/jart/cosmopolitan) builds with `gust cosmocc`, `gust cosmoc++`, `gust make`, `gust ninja` and `gust cmake`. Both halves of each object, for x86-64 and Arm64, are stored and restored together. Try it with [examples/cosmopolitan](examples/cosmopolitan).
- Start a shell with `gust bash`, `gust zsh` or `gust fish`, and every build tool in it goes through Gust. Other commands run as usual.
- Build Arch Linux packages with [`gust makepkg`](docs/cookbook/traditional.md#arch-linux-packages).
- Get [reproducible builds](docs/cookbook/reproducible-builds.md) with Gust. Zig results depend on `SOURCE_DATE_EPOCH`, on workers too, and `gust reprotest` checks a project with the installed `reprotest`. Gust's own release files build to the same bytes in any folder and time zone.
- See how many bytes each Zig job sent and received in the JSON trace, as `wire_sent_bytes` and `wire_received_bytes`.
- Limit how many C and C++ dependency scans run at once with `GUST_CPP_SCAN_JOBS`.
- Check these features with `make input-check`, `make cosmocheck`, `make wirecheck` and `make reprocheck`.

### Changed

- Compile each Zig program once more after this update. The new `SOURCE_DATE_EPOCH` support changes how results are found, so those from 0.8.0 are not reused.
- Store less for each Zig program built with LLVM. Its intermediate `*_zcu.o` files are left out.
- Configure CMake projects that can use ccache optionally. Any mention of a compiler launcher used to switch Gust off.

### Fixed

- Use the outer build's workers when Gust runs inside Gust, as in `gust make CC='gust cc'`. The inner compiles stayed on the client.
- Stop an endless loop when a `cc` on `PATH` is a script that runs `gust cc`.
- Store every local result in Ninja builds. Ninja could delete the dependency file first.
- Keep `gust cargo build` on the workers when a program started by `gust cargo run` calls it.
- Give files from the cache the permissions that your `umask` asks for, as a compiler does. They were always readable by everyone.

## 0.8.0 - 2026-12-31

### Added

- Cache Zig programs that compile C, C++ or assembler files, link the C library or link system libraries, on Linux clients. One C file used to send the whole program back to Zig. A new checkout of the C library zstd, packaged for Zig, now builds in [0.13 instead of 2.5 seconds](docs/reports/zig-c-code.md). Gust remembers every header and library that a result used, and every place where another one would have been found first.
- Store Rust libraries that your machine compiled during a build with workers, not only those from workers. A clean build of 32 crates fell from about 32 seconds to [0.8 seconds](docs/reports/rust-rebuilds.md). Crates that run procedural macros are left out, because a macro can read files without reporting them.
- Keep worker sessions open between Cargo builds, as Zig builds already do. Both use the same ones.
- Link Rust programs on workers from Debian and Ubuntu clients that use GCC.
- Check the cache for C code with `make ccodecheck`. It changes headers, libraries and options, and compares the files the compiler opens with Gust's notes.

## 0.7.0 - 2026-12-31

### Added

- Run concurrent Zig jobs on each enrolled worker, all over one session per machine. Only the first job waits for the session to open. Limit compiles by worker CPU capacity, avoid duplicate shared uploads and set the number of jobs with `GUST_WORKER_SLOTS`.
- Build on SSH hosts, containers, pods and anything else that can run a command. Set `GUST_PROVIDER` to `ssh` or to [your own command](docs/cookbook/providers.md). Sortie stays the default.
- Choose a worker in the same time for any size of fleet. Machines a build does not need cost nothing, and a job whose machine cannot be opened tries the next one. SSH logins that a busy gateway refuses are tried again.
- Reach every worker behind a gateway over one SSH connection. Gust starts a [relay](docs/decisions/0005-relay.md) on the gateway, which carries all streams and keeps idle workers for the next build. If it cannot run there, each stream gets its own connection as before.
- Compile Cargo projects on workers with Linux x86-64 on both sides. This covers libraries, proc macros, build scripts and executables with [supported links](docs/cookbook/traditional.md#cargo-and-rustc). Workers use your own Rust compiler, which Gust sends once. Cargo stays in charge and runs build scripts on your machine.
- Send Cargo's overflow to workers with a job count above your CPU count, such as `gust cargo build -j 32`. Your machine compiles first, and a worker gets its first job only after it has the compiler. Without a higher count, Cargo uses sccache as before. See the [measurements](docs/reports/rust-routing.md).
- Choose the Rust compiler for workers and local builds with `gust workers set --rustc` or `GUST_RUSTC`. Cargo's own compiler settings take precedence. If a worker's CPU cannot run the compiler, Gust says so once and compiles locally.
- See where the time of each Rust job went in the JSON trace: scan, connection, compiler setup, queue, transfer and compilation. Up to four Sortie connections per worker carry transfers at the same time.

### Changed

- Remember Zig's environment, native CPU and build runner between builds on Linux, until something they depend on changes. Check the toolchain on several threads. A warm build graph fell from [15.5 to 8.9 ms](docs/reports/startup.md), and a warm object from 8.4 to 3.9 ms.
- Cache the compiled `build.zig` with Zig 0.17 on Linux. A cached build of the example in a new checkout or after deleting `.zig-cache` fell from about 620 to 60 ms.
- Leave correct Zig outputs in place instead of writing them again. A warm build of eight debug programs fell from [60.8 to 10.3 ms](docs/reports/outputs.md).
- Share the data of large cached outputs on Linux file systems that support it, such as Btrfs and XFS. Other file systems copy as before.

### Fixed

- Free a worker about a minute after its client was killed. Before, the worker process could stay forever, and if it was receiving a file, later builds waited for that file on the same machine.
- Stop workers with a normal termination signal, even while they wait for a client.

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
