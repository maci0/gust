---
kind: index
topic: gust
audience: users, operators, contributors
---

# Gust documentation

| Task | Page |
| --- | --- |
| Run a complete example | [Quick start](../README.md#quick-start) |
| Check which languages and compilers Gust can cache or distribute | [Supported programming languages](contracts/languages.md) |
| Find out what was asked for and how to work | [The brief](brief.md) |
| Use Gust from an agent | [Agent skill](../skills/gust/SKILL.md) |
| Fix a problem | [Troubleshooting](cookbook/troubleshooting.md) |
| Update or roll back an installation | [Update guide](cookbook/update.md) |
| Look up a setting or file location | [Configuration](contracts/configuration.md) |
| Decide which machines to trust and see what is sent | [Trust and privacy](architecture/trust.md) |
| Look up a term | [Glossary](glossary.md) |
| Find the code, Make target or check for a change | [Development guide](cookbook/development.md) |
| Measure whether a change made builds faster or cheaper | [Performance cookbook](cookbook/performance.md) |
| Support a new Zig version | [Zig version cookbook](cookbook/zig-version.md) |
| Add or change documentation | [Documentation cookbook](cookbook/documentation.md) |
| Learn from an earlier failure | [Runaway test, 2026-12-31](incidents/2026-12-31-runaway-test.md) |
| Wrap Make, CMake, Ninja, Cargo, Rebrew and compiler drivers | [Traditional compiler tools](cookbook/traditional.md) |
| Choose a command or interpret a trace | [CLI contract](contracts/cli.md) |
| Follow a build from the client to an installed file | [Build architecture](architecture/build.md) |
| Understand why work is split by compiler invocation | [Decision 0001](decisions/0001-compiler-boundary.md) |
| See the releases ahead and what each needs | [Milestones](roadmaps/plan.md#milestones) |
| Understand why sessions stay open | [Decision 0003](decisions/0003-kept-sessions.md) |
| Understand the use of Go's SIMD package | [Decision 0004](decisions/0004-simd-scanner.md) · [Measurements](reports/scanner.md) |
| Understand the language split | [Decision 0002](decisions/0002-implementation.md) |
| Keep tests off the desktop, including cross-compiles | [Headless checks and Gamescope](cookbook/headless.md) |
| Verify reproducible builds (`SOURCE_DATE_EPOCH`, `BUILD_PATH_PREFIX_MAP`, `diffoscope`) | [Reproducible builds](cookbook/reproducible-builds.md) |
| Set up trusted Sortie workers | [Sortie setup](cookbook/sortie.md) |
| Use SSH hosts, containers or pods as workers | [Other providers](cookbook/providers.md) |
| Route C and C++ cache misses to the same machines | [distcc over Sortie](cookbook/distcc.md) |
| Verify worker distribution and recovery | [Fleet verification](cookbook/fleet.md) |
| Test a change and reproduce a cache hit | [Verification](cookbook/verification.md) |
| Compare a Zig shim with the Go executable | [Compiler shim measurements](reports/shim.md) |
| Compare all eight Go and Zig combinations | [Component and network measurements](reports/engines.md) |
| Compare warm Make and Cargo dispatch | [Shared compiler shim measurements](reports/delegation.md) |
| Check whether preprocessed input is enough for C or C++ | [Preprocessing counterexamples](reports/cpp-preprocessing.md) |
| Check the inputs and outputs a native Rust worker would need | [Rust dependency and artifact checks](reports/rust-inputs.md) |
| See what leaving correct outputs in place saves | [Output measurements](reports/outputs.md) |
| See what remembering startup answers saves | [Startup measurements](reports/startup.md) |
| See how the CPU query affects startup | [Native CPU detection](reports/native.md) |
| See what session reuse saves | [Session measurements](reports/sessions.md) |
| Compare one shared connection with many | [Relay measurements](reports/relay.md) |
| Compare cached builds with Zig alone | [Warm build measurements](reports/warm-builds.md) |
| See what caching C code in Zig projects saves | [C code measurements](reports/zig-c-code.md) |
| Decide whether workers will speed up a build | [Zig](reports/routing.md) · [Cargo](reports/rust-routing.md) · [C and C++](reports/cpp-workers.md) · [repeated Cargo builds](reports/rust-rebuilds.md) |
| Compare toolchain verification costs | [Toolchain measurements](reports/toolchain.md) |
| Compare hashing and gzip for compiler inputs and outputs | [Transfer measurements](reports/codecs.md) |
| Measure Protocol v9 wire byte reduction (99%+) | [Wire transfer measurements](reports/wire.md) |
| Compare current behavior with the plan | [Roadmap](roadmaps/plan.md) · [Target projects](roadmaps/target-projects.md) · [Changelog](../CHANGELOG.md) |
| Review the Go toolchain and performance checks | [Go 1.27 adoption](roadmaps/go.md) |
| Rehearse a tagged build or install an asset | [Release guide](../RELEASES.md) |
| Contribute a change or report a security problem | [Contributing](../CONTRIBUTING.md) · [Security policy](../SECURITY.md) |
| Change Gust or its documentation | [Contributor instructions](../AGENTS.md) |

## Requirements and decisions

| Document | Answers |
| --- | --- |
| [The brief](brief.md) | What did the owner ask for, in which way of working? |
| [PRD 0001 · Gust](prds/0001-gust.md) | Who is Gust for, what must it do, and what is done? |
| [0001 · Distribute whole compiler invocations](decisions/0001-compiler-boundary.md) | Why is one compilation never split? |
| [0002 · Zig for the shim, Go for the service](decisions/0002-implementation.md) | Why two languages? |
| [0003 · Keep Sortie sessions open](decisions/0003-kept-sessions.md) | Why is there a background process? |
| [0004 · Use Go's SIMD package](decisions/0004-simd-scanner.md) | Why depend on an experimental package? |
| [0005 · Run a relay on the gateway](decisions/0005-relay.md) | Why does Gust also run on the SSH host? |

Decisions are Gust's architecture decision records, often called ADRs. Questions that are still open live at the end of the [design](#designs) they affect.

## Designs

A design explains how a feature works before and after it is built. The list is in order of priority, and **Zig comes first**. Its `status` is `planned`, `in progress` or `implemented`.

| Design | Status |
| --- | --- |
| [Compile Zig on Gust workers](designs/zig-workers.md) | In progress |
| [Cache Zig programs that use C](designs/zig-c-code.md) | In progress |
| [One connection for any number of machines](designs/large-fleets.md) | In progress |
| [Build on anything that can run a command](designs/providers.md) | In progress |
| [Run several jobs per worker](designs/worker-slots.md) | Implemented |
| [Compile where it finishes first](designs/scheduling.md) | Implemented |
| [Prove Gust on real Zig projects](designs/project-coverage.md) | Planned |
| [Make the hot path do less](designs/hot-path.md) | In progress |
| [A command line that explains itself](designs/cli.md) | In progress |
| [Reuse Sortie sessions](designs/sessions.md) | Implemented |
| [Install and update without a checkout](designs/install.md) | In progress |
| [Link C, C++ and Rust faster](designs/linking.md) | Planned |
| [Compile C and C++ on Gust workers](designs/cpp-workers.md) | In progress |
| [Cache Cosmopolitan builds transparently](designs/cosmopolitan.md) | Implemented |
| [Compile Rust crates on Gust workers](designs/rust-workers.md) | In progress |
| [Rebrew command and compiler boundary](designs/rebrew.md) | Implemented |

## Research

Research notes record what outside sources say, when they were read and what follows for Gust.

| Note | Question |
| --- | --- |
| [Go 1.27](research/go-1.27.md) | Which language, runtime and library changes should Gust use? |
| [Reaching machines](research/reaching-machines.md) | How do distcc, icecream, sccache and Remote Execution connect to their machines? |
| [Zig and scheduling](research/zig-and-scheduling.md) | How does Zig schedule work, and how do other tools choose between local and remote? |
| [C code in Zig projects](research/zig-c-inputs.md) | Which files does Zig read when a project contains C code? |
| [C, C++ and linkers](research/cpp-and-linkers.md) | How do other tools find inputs and ship compilers, and which linkers are ready? |
| [Cosmopolitan toolchain](research/cosmopolitan.md) | How does `cosmocc` compile fat APE objects, and why does `ccache` break it? |
| [Rust](research/rust.md) | What does a safe cache key for a Rust crate need? |
| [Rebrew CLI and sandbox research](research/rebrew.md) | Where does Rebrew resolve and isolate compiler actions? |
| [Command line standards](research/cli-standards.md) | Which rules from cli-anything, the CLI Spec and Gauntlet fit Gust? |

## Reports

- [Guild verify preflight and Rebrew CLI parity](reports/rebrew.md)

## Templates

Copy one of these when you add a page. Each explains what belongs in it.

| Page | Template |
| --- | --- |
| Product requirements | [templates/prd.md](templates/prd.md) |
| Design | [templates/design.md](templates/design.md) |
| Decision | [templates/decision.md](templates/decision.md) |
| Cookbook | [templates/cookbook.md](templates/cookbook.md) |
| Report | [templates/report.md](templates/report.md) |
| Incident | [templates/incident.md](templates/incident.md) |
| Research | [templates/research.md](templates/research.md) |

## Where a new fact belongs

A cookbook gives a repeatable procedure and a way to check it. A contract defines externally visible behavior. Architecture maps running code to the files that implement it. A research note records outside sources with links and dates. A design describes a feature, its alternatives and its checks. A decision records a choice and its consequences. Preserve accepted decisions and supersede them with a linked record when needed. Reports keep dated evidence and reproduction details. Roadmaps track future work separately from shipped behavior.

Every page under `docs/` carries `kind`, `topic` and `audience` metadata. Link to the page that owns a fact rather than keeping multiple copies in sync.
