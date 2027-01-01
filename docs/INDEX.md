---
kind: index
topic: gust
audience: users, operators, contributors
---

# Gust documentation

| Task | Page |
| --- | --- |
| Run an example | [Quick start](../README.md#quick-start) |
| Owner requirements and working rules | [The brief](brief.md) |
| Use Gust from an agent | [Agent skill](../skills/gust/SKILL.md) |
| Fix a problem | [Troubleshooting](cookbook/troubleshooting.md) |
| Update or roll back | [Update guide](cookbook/update.md) |
| Settings and file paths | [Configuration](contracts/configuration.md) |
| Trust boundaries and data sent | [Trust and privacy](architecture/trust.md) |
| Vocabulary | [Glossary](glossary.md) |
| Code map, Make targets, and checks | [Development guide](cookbook/development.md) |
| Measure performance or resource changes | [Performance cookbook](cookbook/performance.md) |
| Support a new Zig version | [Zig version cookbook](cookbook/zig-version.md) |
| Add or edit docs | [Documentation cookbook](cookbook/documentation.md) |
| Postmortem | [Runaway test, 2026-12-31](incidents/2026-12-31-runaway-test.md) |
| Wrap Make, CMake, Ninja, Cargo, and compilers | [Traditional compiler tools](cookbook/traditional.md) |
| Commands and traces | [CLI contract](contracts/cli.md) |
| Build pipeline architecture | [Build architecture](architecture/build.md) |
| Why work splits by compiler call | [Decision 0001](decisions/0001-compiler-boundary.md) |
| Upcoming releases | [Milestones](roadmaps/plan.md#milestones) |
| Why sessions stay open | [Decision 0003](decisions/0003-kept-sessions.md) |
| Go SIMD package decision | [Decision 0004](decisions/0004-simd-scanner.md) · [Measurements](reports/scanner.md) |
| Go/Zig language split | [Decision 0002](decisions/0002-implementation.md) |
| Headless checks and Gamescope | [Headless checks](cookbook/headless.md) |
| Reproducible builds (`SOURCE_DATE_EPOCH`, `BUILD_PATH_PREFIX_MAP`, `diffoscope`) | [Reproducible builds](cookbook/reproducible-builds.md) |
| Set up trusted Sortie workers | [Sortie setup](cookbook/sortie.md) |
| SSH, container, or pod workers | [Other providers](cookbook/providers.md) |
| C/C++ cache misses over Sortie | [distcc over Sortie](cookbook/distcc.md) |
| Verify worker distribution and recovery | [Fleet verification](cookbook/fleet.md) |
| Test changes and cache hits | [Verification](cookbook/verification.md) |
| Zig shim vs Go binary | [Shim measurements](reports/shim.md) |
| Eight-way Go/Zig engine comparison | [Engine measurements](reports/engines.md) |
| Warm Make and Cargo dispatch | [Delegation measurements](reports/delegation.md) |
| C/C++ preprocessing limits | [Preprocessing counterexamples](reports/cpp-preprocessing.md) |
| Native Rust worker inputs/outputs | [Rust input checks](reports/rust-inputs.md) |
| In-place output retention savings | [Output measurements](reports/outputs.md) |
| Startup memoization savings | [Startup measurements](reports/startup.md) |
| Native CPU query overhead | [Native CPU detection](reports/native.md) |
| Session reuse savings | [Session measurements](reports/sessions.md) |
| Shared relay vs per-stream SSH | [Relay measurements](reports/relay.md) |
| Cached builds vs plain Zig | [Warm build measurements](reports/warm-builds.md) |
| Caching C code in Zig projects | [C code measurements](reports/zig-c-code.md) |
| Local vs remote routing | [Zig](reports/routing.md) · [Cargo](reports/rust-routing.md) · [C/C++](reports/cpp-workers.md) · [repeated Cargo](reports/rust-rebuilds.md) |
| Toolchain verification costs | [Toolchain measurements](reports/toolchain.md) |
| Hashing and gzip for transfers | [Transfer measurements](reports/codecs.md) |
| Protocol v9 wire byte reduction (99%+) | [Wire measurements](reports/wire.md) |
| Plan, targets, and history | [Roadmap](roadmaps/plan.md) · [Target projects](roadmaps/target-projects.md) · [Changelog](../CHANGELOG.md) |
| Go toolchain adoption | [Go 1.27 adoption](roadmaps/go.md) |
| Rehearse or install releases | [Release guide](../RELEASES.md) |
| Contribute or report security issues | [Contributing](../CONTRIBUTING.md) · [Security policy](../SECURITY.md) |
| Agent and contributor rules | [AGENTS.md](../AGENTS.md) |

## Requirements and decisions

| Document | Answers |
| --- | --- |
| [The brief](brief.md) | Owner requirements and working rules |
| [PRD 0001 · Gust](prds/0001-gust.md) | Users, requirements, and completion state |
| [0001 · Distribute whole compiler invocations](decisions/0001-compiler-boundary.md) | Why a single compilation is never split |
| [0002 · Zig for the shim, Go for the service](decisions/0002-implementation.md) | Why two languages |
| [0003 · Keep Sortie sessions open](decisions/0003-kept-sessions.md) | Why a background keeper exists |
| [0004 · Use Go's SIMD package](decisions/0004-simd-scanner.md) | Why depend on `GOEXPERIMENT=simd` |
| [0005 · Run a relay on the gateway](decisions/0005-relay.md) | Why Gust runs on the SSH gateway |

Decisions are ADRs (`docs/decisions/`). Open questions live at the end of the [design](#designs) they affect.

## Designs

Ordered by priority (**Zig first**). `status` is `planned`, `in progress`, or `implemented`.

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

## Research

Primary-source notes with dates and takeaways for Gust.

| Note | Question |
| --- | --- |
| [Go 1.27](research/go-1.27.md) | Language, runtime, and stdlib changes to adopt |
| [Reaching machines](research/reaching-machines.md) | How distcc, icecream, sccache, and REAPI connect |
| [Zig and scheduling](research/zig-and-scheduling.md) | Zig scheduling and local-vs-remote heuristics |
| [C code in Zig projects](research/zig-c-inputs.md) | Files Zig reads when compiling C code |
| [C, C++ and linkers](research/cpp-and-linkers.md) | Input discovery, toolchain shipping, and fast linkers |
| [Cosmopolitan toolchain](research/cosmopolitan.md) | How `cosmocc` builds fat APE objects and why `ccache` breaks it |
| [Rust](research/rust.md) | Safe cache key inputs for Rust crates |
| [Command line standards](research/cli-standards.md) | Rules from cli-anything, CLI Spec, and Gauntlet |

## Templates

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

- **Cookbook**: repeatable procedure + verification.
- **Contract**: externally visible behavior.
- **Architecture**: running code mapped to files.
- **Research**: dated external sources and links.
- **Design**: feature plan, alternatives, and checks.
- **Decision**: architectural choice and consequences (preserve accepted ADRs; supersede via a linked record).
- **Report**: dated measurements and reproduction steps.
- **Roadmap**: planned work separate from shipped behavior.

Every page under `docs/` requires `kind`, `topic`, and `audience` front matter. Link to the canonical page rather than duplicating facts.
