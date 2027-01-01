---
kind: brief
topic: the owner's requirements and standing instructions
audience: contributors, agents
---

# The brief

This page records what the owner asked for. Read it before the [work queue](roadmaps/plan.md). When an instruction changes, update this page in the same change. **Nobody should have to give the same instruction twice.**

## What Gust is

Gust means **Give Us Spare Threads**. distcc and ccache were the old way. A small shim took the C compiler's place and did the work in the background, including for cross-compilation. Gust brings that to Zig, across Sortie machines, and keeps it available for older toolchains.

| Requirement | Where it lives |
| --- | --- |
| Transparent distributed compilation and caching for Zig. **Zig comes first**, before C, C++ and Rust, in the code, the plan and the documentation. | [Zig workers](designs/zig-workers.md) · [Architecture](architecture/build.md) |
| Get all ten flagship projects building through normal commands prefixed with Gust. Automatically split eligible compiler jobs across trusted worker cores without project edits, external compiler wrappers, or per-project remote settings. | [Flagship targets](roadmaps/target-projects.md#flagship-targets-10) |
| Create additional named Gust Sortie sessions as needed for the flagship checks. Launch serially within the active testing allocation and verify placement on enrolled workers. | [Sortie enrollment](cookbook/sortie.md#enroll-sessions-once) |
| Prefix the usual command with `gust zig`, `gust make` or `gust cargo`. Gust does whatever it takes. | [Command line](contracts/cli.md) |
| Cross-compilation works the same way | [Fleet checks](cookbook/fleet.md) |
| Use distcc, ccache and sccache transparently for traditional projects | [Compiler wrappers](cookbook/traditional.md) |
| Run the installed Rebrew CLI with its own CMake graph, runner and isolation. Compare compile-only objects against plain Rebrew using local Guild and HolidayDecomp inputs and publish sanitized measurements. | [Rebrew boundary](designs/rebrew.md) |
| Distribute eligible stock Rebrew compiler work from both `gust cmake` and `gust rebrew verify`. The toolchains are configured on Gust workers. The Rebrew project keeps its normal local configuration. | [Rebrew boundary](designs/rebrew.md) |
| Benchmark the pinned Guild Rebrew `verify` workflow across all available configured targets against `gust rebrew verify`. Keep the checkout and metadata isolated, use `--no-promote`, and verify the root and nested command surface through help. Launcher objects are ancillary evidence. | [Rebrew boundary](designs/rebrew.md) |
| For the Guild full-verify benchmark, use the prepared local headless unshare route with Wine preferred and the same runner for both measurements. Keep inputs on this host. Report a Wine preflight failure explicitly before using any alternative. | [Rebrew boundary](designs/rebrew.md) |
| Work with [Sortie](https://github.com/maci0/sortie) machines, end to end, including setting up and reusing the connection | [Sortie guide](cookbook/sortie.md) · [connection work](roadmaps/plan.md#2-sortie-distribution) |
| No limit on the number of machines. The same design has to serve four, 100,000 and even a billion, in an elegant way. Never cap connections or logins. | [Large fleets](designs/large-fleets.md) |
| Distributed compilation for the long term, not specialized on Sortie. Sortie is one provider, and the default. | [Providers](designs/providers.md) |
| One universal Zig shim for every compiler. Go for the coordinator, cache and workers. | [Decision 0002](decisions/0002-implementation.md) |
| Few dependencies. One executable to install. | [Decision 0002](decisions/0002-implementation.md) |
| Faster C and C++ linking | [Linking work](roadmaps/plan.md#4-make-cmake-ninja-c-and-c) |
| Accelerate stock Guild Rebrew builds and full verification on Sortie through `gust cmake` and `gust rebrew verify`. Keep the normal Rebrew project and runner configuration. | [Rebrew compiler boundary](designs/rebrew.md#sortie-worker-route) |
| Install, update and everyday conveniences on a par with [Gauntlet](https://github.com/maci0/gauntlet) | [Release readiness](roadmaps/plan.md#release-readiness) |
| A beautiful README. Pleasant for people, and equally usable by agents. It opens with what Gust is for: the problem, what changes for the reader, and a picture of it. Lists of features come later. Model it on the READMEs of Gauntlet, Batoneer, NiimBench, Coppiz and Sortie. | [README](../README.md) · [Agent skill](../skills/gust/SKILL.md) |
| The Sortie integration is explained well enough to use without asking | [Sortie guide](cookbook/sortie.md) |

## Performance

Reduce total wire bytes by 99% on a large compilation such as Linux. Count both directions, identify the baseline and cache state, and verify the resulting objects and worker route.

Reduce full sender and receiver processing time by 99% on real Zig outputs and submit the changes for review. Include reconstruction, verification and publication. Report framing and wire bytes separately.

The owner's targets are **10,000× faster** and **99% fewer resources**, with no loss of intended behavior. That includes SIMD and other hot-path work. Pursue them in every part of the build that Gust controls.

Two limits apply, and reports must say so plainly.

- A new compilation still has to run the real compiler. Gust can run independent compilations in parallel or skip repeated ones. It cannot make one compiler process 10,000 times faster.
- A cache hit still has to check its inputs and restore verified outputs.

Publish the ratio that was measured, along with the workload and the baseline. The [resource evidence task](roadmaps/plan.md#3-performance-and-resource-use) tracks the numbers.

## Go

Build with the newest stable Go 1.27 release. Read its release notes and patch history, and carry anything relevant into the [Go adoption page](roadmaps/go.md) and the work queue.

## How to work

1. **Keep going.** A release, a green test run or a finished feature is a checkpoint. Continue with the next open task until the queue is empty or the owner says stop.
2. **Write it down first.** Record a new instruction here, in [AGENTS.md](../AGENTS.md) or in the [plan](roadmaps/plan.md) before starting the work. Then follow the plan. Plan each release as a [milestone](roadmaps/plan.md#milestones), and write a [design](INDEX.md#designs) before building a larger feature.
3. **Keep every document current.** Each change updates its guide, contract, roadmap and changelog. Add a missing page when you notice the gap.
4. **Commit and push very frequently.** Push each finished document, fix or tested step on its own, instead of collecting a day's work. Contributors without push access open a pull request instead, so no committed tool may demand a push. Cut verified releases regularly.
5. **Prefer reusable tools.** Use general scripts with parameters rather than one-off commands. See [the policy](../AGENTS.md#reusable-tools-first).
6. **Automate anything deterministic.** If a program can perform or check a step, make it do so every time. See [the policy](../AGENTS.md#deterministic-automation-is-the-default).
7. **Run headlessly.** No windows on the desktop and no Wine. Use Gamescope's headless backend if a compositor is essential. See [the guide](cookbook/headless.md).
8. **Never overload the owner's machine.** Run every check inside the wrapper's [resource limits](cookbook/headless.md#resource-limits). A runaway test once exhausted its memory and killed the owner's applications.
9. **Weigh options honestly.** Compare alternatives from a clean start. Never favor one because it is already written.
10. **Answer directly.** Lead with the result. Keep progress reports short, and link the commit when reporting finished work.
11. **Make documentation work visible.** Change documents with an edit tool so the owner can see each change, not through a script. Say "done" only after the change is on GitHub, and name the files.
12. **Plan first, then work without check-ins.** Requirements, plan, designs and instructions have to be complete enough to continue alone. Ask only when a decision is the owner's to make, and keep working on other tasks meanwhile.

13. **Never use agent memory.** Work moves between machines, so everything belongs in committed documents. The project [settings](../.claude/settings.json) disable Claude Code's memory.
14. **Do the research.** Read changelogs and primary sources online before planning. Record the source, the date and what follows for Gust in [research](INDEX.md#research). Do not write a design from recollection.
15. **Use what new tools offer.** When a release brings something useful, such as SIMD in Go 1.27, test it on Gust's own work and adopt it if it wins.

16. **Run slow work in the background.** Anything that can take longer than 30 seconds is a background task, so the owner can always get an answer. A [hook](../scripts/hooks/require-background.sh) enforces this. See [the rule](../AGENTS.md#background-work).

## Machines and helpers

- Prefix every Sortie VM with `gust-`. Four sessions are allocated to this project for testing. Use them freely. Never touch a machine with another prefix.
- Up to **two subagents** may help. Earlier, larger allowances were temporary and have expired.
- Only the Gust repository identity may be sent to the VM provider when launching a session.

## Reference projects

Follow these for release process and documentation structure.

| Project | What to borrow |
| --- | --- |
| [Gauntlet](https://github.com/maci0/gauntlet) | Install, update, `doctor`, Make targets and release checks |
| Batoneer, not public | Agent skill, safe installation and documentation index |
| [Turbopaseo](https://github.com/maci0/turbopaseo) | Guides, measurements and research kept apart |
| [Coppiz](https://github.com/ywy50/coppiz) | Decision records, glossary, brief and roadmap |
| [cli-anything](https://github.com/maci0/cli-anything) | Command line rules for people and agents. See [what fits Gust](research/cli-standards.md) |
