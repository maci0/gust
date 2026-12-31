# Working on Gust

Gust means **Give Us Spare Threads**. Zig is the first priority. The user should be able to prefix an ordinary build with `gust`, reuse verified outputs and distribute eligible work without changing the project.

## Start here every session

1. Read [the brief](docs/brief.md). It holds the owner's requirements and standing instructions. **Never make the owner repeat one.** The [PRD](docs/prds/0001-gust.md) turns them into numbered requirements with their current state. Update that state together with the work.
2. Run `make plan`. Run it again **during the current session after every checkpoint** and when resuming after a context change.
3. Take the next open task in order of dependency, with Zig first. Finish its code, tests, documentation and roadmap entry together.
4. Commit, push and return to step 2.

**Do not stop while authorized tasks remain open.** A release, a passing check or a context change is a checkpoint. Mark a task complete only with linked evidence.

**Write new instructions down before acting on them.** Put requirements in the brief, working rules in this file, tasks in the plan and feature designs in [docs/designs](docs/INDEX.md#designs). Write the design before a feature that changes behavior or spans several packages. Push that change first. When the owner asks for documentation, do it before any other work and reply with the commit link. Edit documents with a visible edit tool, never through a script, and confirm the push before calling them done.

**Never use agent memory for this project.** Work happens on several machines, and memory stays on one of them. Everything worth remembering goes into a committed document: requirements in the brief, rules here, tasks in the plan, findings in [research](docs/INDEX.md#research) or reports. [.claude/settings.json](.claude/settings.json) turns Claude Code's automatic memory off. Other agents follow the same rule.

**Research before writing a design.** Read current primary sources, record them with links and dates under `docs/research/`, and mark anything unverified. Test a claim on this code where possible.

Read the [current plan and acceptance checks](docs/roadmaps/plan.md) and [language decision](docs/decisions/0002-implementation.md) before the first change. The [development guide](docs/cookbook/development.md) has the code map, every Make target and the checks required for each kind of change. Check the working tree, recent commits and [changelog](CHANGELOG.md) before choosing the next task. Preserve unrelated work. Use the [quick start](README.md#quick-start) and [documentation index](docs/INDEX.md) to find the relevant contract and verification instructions.

- Keep **one small universal Zig shim and one Go coordinator** in one release executable. Go owns policy, scheduling, hashing, caches, transfers and Sortie workers. The shim forwards compiler calls or executes the selected tool. Preserve the actual compiler and project settings. Benchmark changes against the existing route.
- Apply [headless operation](docs/cookbook/headless.md), [reusable tooling](#reusable-tools-first), [deterministic checks](#deterministic-automation-is-the-default) and [reproducible builds](#reproducible-builds-are-non-negotiable) from the first command, including investigations, benchmarks and delegated subtasks. Carry those requirements into every task and handoff.
- Use at most two subagents unless the owner grants more. Use only the allocated `gust-` sessions. Respect the user's current time, fleet and delegation limits. Time-limited permissions end with the task they covered. Never treat a historical allocation, benchmark size or example as new authorization.
- Protect personal details, credentials and private project data. Use only authorized destinations and repository contexts. Keep local identities, secrets, gateway names and session state out of committed fixtures and logs.
- Keep the [roadmap](docs/roadmaps/plan.md) accurate as work lands. Distinguish implemented behavior, verified results and future work. Record unfinished changes and specific blockers so a fresh session can resume without relying on chat history.

## Background work

**Every command that can take longer than 30 seconds runs as a background task.** This covers test suites, smoke and fleet checks, benchmarks, fuzzing, live worker runs and release steps. Start it, keep working or answer the owner, and read the result when it finishes. Never sit in a foreground command while the owner is waiting.

- In Claude Code, set `run_in_background`. A [hook](scripts/hooks/require-background.sh) refuses known slow commands and any foreground time limit above 30 seconds. `make check` tests the hook.
- In Paseo or another agent, use its background task or terminal feature. The same limit applies.
- Give each background command its own time limit and log. Keep the [resource limits](docs/cookbook/headless.md#resource-limits). Run independent checks at the same time only if the machine has room.
- Before finishing a task, collect every result and check for leftover processes. A background task that was started is not a check that passed.

When a new slow command appears, add it to the hook and its test in the same change.

## Build and verify

- **Run all checks headlessly**, including subagent and release checks. Use [scripts/headless.sh](scripts/headless.sh) for ad hoc tests. It also enforces [memory and process limits](docs/cookbook/headless.md#resource-limits). Never bypass them for anything that starts processes, and check for leftovers after a failed run. Keep Windows and other foreign targets compile-only. Never open Wine or a window on the desktop. If a compositor is essential, use [Gamescope with the headless backend](docs/cookbook/headless.md). If that fails, report the limitation without a visible retry.

- Use the Go and Zig standard libraries where practical. Keep the Go fallback interoperable. Tool-specific code belongs under `internal/`.
- Run `make enginecheck` on Linux x86-64 for changes to the benchmark engines or shim protocol. Run `make shimcheck` after building the native payload and `make traditional-smoke` for Make, Ninja, CMake and Cargo. Follow the [wrapper verification guide](docs/cookbook/traditional.md#verify-the-integration) for installed tools. Never use a timing threshold as a correctness gate. Archive verified measurements only after removing local paths and machine-specific personal data. This repository is public.
- Run `make check` for formatting, vet and race tests. For compiler changes run `make smoke` with Zig 0.17.1, then the [compatibility checks](docs/cookbook/verification.md) for affected versions. Follow the [fleet checks](docs/cookbook/fleet.md) for worker changes. Run `make reprocheck` (and `--self` for build or release changes) to verify [reproducible-builds.org](https://reproducible-builds.org/) compatibility. A successful build can hide a local retry. Assert the trace as well as the outputs.
- For changes to the [distcc Sortie transport](docs/cookbook/distcc.md), use `make distcccheck` with the installed tools and repeat the opt-in live check within the assigned fleet. Keep this transport on one-shot standard streams. Never open a distccd listener.
- Keep generated data, personal paths, credentials and VM session state out of the repository. Use `.scratch/` for experiments. If using Python, run it through uv.

## Compiler and worker boundaries

- Preserve compiler arguments, exit codes, stdout and stderr. Keep the local build runner in charge of dependent steps. Cache only successful compilation. Never replay a program or test result.
- Treat source discovery, compiler identity, target selection and output validation as one cache contract. Change the key format when interpretation changes. Add an invalidation test for every new input type.
- Use only explicitly allocated Sortie sessions named `gust-*`. Never touch another project's machine. Provision serially within the allocation. Keep durable results on the host and never rely on a VM surviving.
- Never send the checkout wholesale, the launcher environment or credentials to a worker. Remote output is executable code. Use trusted workers only.

## Change discipline

- Keep one home for each fact. Follow [the docs map](docs/INDEX.md) and update the relevant guide, contract, roadmap and changelog with each user-visible change. Update the [agent skill](skills/gust/SKILL.md) when a command or trace changes. `make check` fails when a command, setting, trace event, Make target or package is undocumented. Separate intended behavior, decisions, running code and measurement reports. Add a page to the index when it first becomes useful.
- Use a quick start immediately after a README title. Put explanations before executable-only fenced blocks. Keep CLI reference sections and examples aligned.
- **Commit and push very frequently.** Every finished document, fix or tested step gets its own path-scoped commit and an immediate push. Documentation never waits for code. Do not start a second unit while a finished one is uncommitted. Without direct push access, push to a fork and open a pull request. If a push is rejected, fetch, read the new commits, rebase and push again. Never force. Cut verified releases regularly using the [release process](RELEASES.md) with matching notes and checksums. Never move a released tag or add attribution trailers. Keep the structure aligned with Gauntlet, Batoneer, Turbopaseo and Coppiz, and use Raftz and Shoreless as additional documentation references.
- **Comment on every pull request you fix or change.** When you correct, port or leave out something while reviewing or merging, say so on that pull request, before or right after the merge. Name each problem, how it shows, the fixing commit and the test. The author must never have to discover a change in the history. Keep names, hosts and local paths out of the comment.
- For an ongoing implementation request, publishing is a checkpoint. Recheck the [open acceptance checks](docs/roadmaps/plan.md#release-readiness) after each release and continue through the authorized work. Keep installation, upgrades, diagnostics and the agent workflow usable alongside compiler changes. Report a real blocker and keep working on independent items.

## Reusable tools first

Always prefer reusable, general-purpose tooling and scripts wherever practical. This applies to **every task and subtask**, including investigations, VM setup, benchmarks, smoke tests, migrations, packaging and release verification.

- Look for an existing command, library, test fixture or script first. Extend it when that keeps the behavior in one place.
- When a step can recur, turn it into a maintained command, script or automated test in the same change. Take paths, commands, worker lists and versions as inputs. Choose sensible defaults and avoid assumptions about a particular workstation, account, checkout or fleet.
- Include a repeatable example, useful failure diagnostics and a way to verify the result. Test the reusable entry point instead of maintaining a separate hand-run procedure.
- Include reuse and headless operation in delegated tasks and completion checks. Scratch probes are fine for exploration. Move useful findings into maintained tests or tools before closing the task.

## Deterministic automation is the default

**If a task or a check can be expressed deterministically, implement it that way and use it every time.** This applies equally to agents, people, delegated work and CI. Do not rely on an agent improvising the same procedure each run or eyeballing output that a program can check.

1. Define explicit inputs and observable success and failure conditions. Prefer stable ordering, isolated fixtures, fixed or reported seeds, exact tool versions where compatibility matters and bounded waits.
2. Encode the procedure once in production code, a reusable tool or a test. Wire repeatable checks into the appropriate Make target and CI. Fail with a useful nonzero status when an invariant breaks.
3. Check the result itself. For a distributed build, prove which workers compiled which actions, compare output behavior or file contents, and detect unintended local fallback. Keep timing measurements separate from correctness gates.
4. Document how to reproduce the result and any remaining judgment calls. If a check requires live infrastructure, provide a deterministic local test for the protocol and a separate opt-in live check.

## Reproducible builds are non-negotiable

Compatibility with [reproducible-builds.org](https://reproducible-builds.org/) is a **non-negotiable requirement** for both Gust itself and the builds it accelerates.

- **Self-reproducible releases:** Gust's native shims and all four release executables must build bit-for-bit identically across different checkout paths, `TZ`, `LC_ALL`, `umask`, usernames and cache directories. Verify with `scripts/headless.sh go run ./scripts/reprocheck --self --all-targets` before changing build or release packaging. Never introduce timestamps, build-host paths, unsorted maps or nondeterministic metadata into release outputs or manifests.
- **Honor the specifications:** Parse and validate `SOURCE_DATE_EPOCH` and `BUILD_PATH_PREFIX_MAP` via `internal/repro`. Forward validated `SOURCE_DATE_EPOCH` to compilers (and include it in portable cache keys and worker requests without leaking worker-host env). Defer malformed `SOURCE_DATE_EPOCH` values to the underlying compiler so its exact diagnostic and exit code are preserved. Preserve `SOURCE_DATE_EPOCH`, `BUILD_PATH_PREFIX_MAP`, `TZ`, `LC_ALL`, `ZERO_AR_DATE`, `PYTHONHASHSEED` and `-f*-prefix-map` / `--remap-path-prefix` flags unchanged for traditional tools.
- **Byte-for-byte cache and worker parity:** Cached hits and remote worker outputs must match local builds byte-for-byte for every reproducible compiler mode. Never leak local paths (such as `BUILD_PATH_PREFIX_MAP` source prefixes) or launcher environment variables to remote workers. Sort manifests and inputs deterministically.
- **Prove it with `diffoscope`:** Wire reproducible checks into `make reprocheck` and CI. Compare SHA-256 hashes (never timing thresholds) and use `diffoscope` to diagnose any mismatch. Document upstream compiler limits (such as unstripped Zig debug info or multi-threaded `-Odebug` ID ordering) explicitly in [the reproducible builds guide](docs/cookbook/reproducible-builds.md).
