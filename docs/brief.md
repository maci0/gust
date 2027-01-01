---
kind: brief
topic: the owner's requirements and standing instructions
audience: contributors, agents
---

# The brief

Owner requirements and standing instructions. Read before [the work queue](roadmaps/plan.md) and update in the same change when an instruction changes. **Nobody should have to give the same instruction twice.**

## What Gust is

Gust (**Give Us Spare Threads**) brings ccache/distcc-style transparent caching, distribution, and cross-compilation to Zig across Sortie machines while keeping traditional toolchains supported.

| Requirement | Home |
| --- | --- |
| Transparent distributed compilation and caching for Zig. **Zig comes first**, ahead of C, C++, and Rust in code, plan, and docs. | [Zig workers](designs/zig-workers.md) · [Architecture](architecture/build.md) |
| Prefix the usual command (`gust zig`, `gust make`, `gust cargo`); Gust handles the rest. | [CLI](contracts/cli.md) |
| Cross-compilation works identically. | [Fleet checks](cookbook/fleet.md) |
| Transparently wire `distcc`, `ccache`, and `sccache` for traditional projects. | [Compiler wrappers](cookbook/traditional.md) |
| End-to-end [Sortie](https://github.com/maci0/sortie) integration, including connection setup and reuse. | [Sortie guide](cookbook/sortie.md) · [connection work](roadmaps/plan.md#2-sortie-distribution) |
| Unbounded fleet size: same design serves 4, 100,000, or 1,000,000,000 machines; never cap connections or logins. | [Large fleets](designs/large-fleets.md) |
| Provider-agnostic long-term design; Sortie is one provider (the default). | [Providers](designs/providers.md) |
| One universal Zig shim for every compiler; Go for coordinator, cache, and workers. | [Decision 0002](decisions/0002-implementation.md) |
| Minimal dependencies; single executable install. | [Decision 0002](decisions/0002-implementation.md) |
| Faster C and C++ linking. | [Linking work](roadmaps/plan.md#4-make-cmake-ninja-c-and-c) |
| Install, update, and everyday UX on par with [Gauntlet](https://github.com/maci0/gauntlet). | [Release readiness](roadmaps/plan.md#release-readiness) |
| Polished README for humans and agents: open with problem, impact, and visual before feature lists; model on Gauntlet, Batoneer, NiimBench, Coppiz, and Sortie. | [README](../README.md) · [Agent skill](../skills/gust/SKILL.md) |
| Self-sufficient Sortie setup documentation. | [Sortie guide](cookbook/sortie.md) |

## Performance

Targets: **10,000× faster** and **99% fewer resources** without losing intended behavior (including SIMD and hot-path work) across everything Gust controls.

State these two limits plainly in reports:
- A new compilation still runs the real compiler (Gust parallelizes independent compilations or skips repeated ones; it cannot make one compiler process 10,000× faster).
- A cache hit still checks inputs and restores verified outputs.

Publish measured ratios with workload and baseline (tracked in [resource evidence](roadmaps/plan.md#3-performance-and-resource-use)).

## Go

Build with the newest stable Go 1.27 release; track release notes and patches in [Go adoption](roadmaps/go.md) and the plan.

## How to work

1. **Keep going.** Releases, green tests, and finished features are checkpoints; continue open tasks until done or stopped.
2. **Write it down first.** Record new instructions here, in [AGENTS.md](../AGENTS.md), or in [plan.md](roadmaps/plan.md) before acting. Plan releases as [milestones](roadmaps/plan.md#milestones) and write a [design](INDEX.md#designs) before larger features.
3. **Keep docs current.** Update guides, contracts, roadmap, and changelog with every change; fill gaps when noticed.
4. **Commit and push very frequently.** Push each finished doc, fix, or tested step individually (contributors without push access open PRs; no committed tool may require a push). Cut verified releases regularly.
5. **Prefer reusable tools.** Parameterized general scripts over one-off commands ([policy](../AGENTS.md#reusable-tools-first)).
6. **Automate anything deterministic.** Encode repeatable procedures/checks in code ([policy](../AGENTS.md#deterministic-automation-is-the-default)).
7. **Run headlessly.** No desktop windows or Wine; use Gamescope headless if a compositor is required ([headless.md](cookbook/headless.md)).
8. **Never overload the owner's machine.** Enforce wrapper [resource limits](cookbook/headless.md#resource-limits) (prevents OOM kills like the runaway test incident).
9. **Weigh options honestly.** Compare alternatives from scratch, never favoring existing code.
10. **Answer directly.** Lead with the result, keep progress concise, and link the commit.
11. **Make doc edits visible.** Edit docs with an edit tool, never a script; report "done" only after pushing to GitHub, naming the files.
12. **Plan first, work autonomously.** Keep docs complete enough to continue without check-ins; ask only for owner decisions while continuing independent tasks.
13. **Never use agent memory.** Persist everything in committed docs ([.claude/settings.json](../.claude/settings.json) disables Claude Code memory).
14. **Research primary sources.** Record source, date, and takeaways in [research](INDEX.md#research) before designing; never design from recollection.
15. **Adopt useful new toolchain features** (e.g., Go 1.27 SIMD) after benchmarking on Gust workloads.
16. **Run slow work (>30 s) in the background.** Enforced by [hook](../scripts/hooks/require-background.sh) ([rule](../AGENTS.md#background-work)).

## Machines and helpers

- Prefix every Sortie VM with `gust-`. Four test sessions are allocated; use freely, never touch other prefixes.
- At most **two subagents** (earlier larger allowances expired).
- Send only the Gust repository identity to the VM provider when launching sessions.

## Reference projects

| Project | Borrow |
| --- | --- |
| [Gauntlet](https://github.com/maci0/gauntlet) | Install, update, `doctor`, Make targets, release checks |
| Batoneer (private) | Agent skill, safe install, doc index |
| [Turbopaseo](https://github.com/maci0/turbopaseo) | Separate guides, measurements, and research |
| [Coppiz](https://github.com/ywy50/coppiz) | ADRs, glossary, brief, roadmap |
| [cli-anything](https://github.com/maci0/cli-anything) | Human/agent CLI rules ([summary](research/cli-standards.md)) |
