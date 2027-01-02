---
kind: design
topic: sustained distributed Zig compilation
audience: users, operators, contributors
status: in progress
---

# Can one build keep the client and four workers compiling together?

## Goal

Find a workload that naturally distributes a substantial share of new compilation. Only then measure how often discovery helps another checkout of the same code. Publish the [pilot](https://ywy50.github.io/gust/?tab=sustained) before the first run.

## Current behavior

The [earlier study](../reports/worker-cache-discovery.md#where-the-work-ran) completed new work on multiple VMs in some first builds. With discovery, workers produced 229 of 16,282 newly compiled results. [Job capacity and CPU accounting](../research/zig-and-scheduling.md#measuring-simultaneous-compilation) explain why a bigger project alone may leave the distribution unchanged.

## Design

1. **Screen useful work.** Use the Linux Ryzen 9 7950X client with the existing SSH gateway to the four Sortie VMs on the X570 host. Run the [JSON workload](../../scripts/projectcheck/json_workload_test.go) at 512, 1,024, 2,048 and 4,096 independent programs in one Zig build. Use the generator directly in the test so the ordinary project's CLI limit stays intact. Run one first build per revision per size, baseline first at 512, reversing order at every size. Stop at the first size that passes on both revisions. Always finish both sides of a size.
2. **Count accepted work.** Every numbered program must yield exactly one new compile result and match plain Zig. Count an uncached, accepted worker completion once. Divide by all numbered programs. Require at least 25% and at least one such completion from each of the four VMs in each build. Exclude the six other graph actions from this ratio. Report their outcomes in the full totals. Hits, reservations, work overtaken by the client and requests that fail cannot earn credit. Equal-sized actions are a proxy for useful work. CPU cost can vary.
3. **Verify sustained use.** Only for a size passing step 2, repeat three new pairs with concurrent compiler CPU measurements. Use consecutive one-second intervals on the controller's monotonic clock. Require at least 30 complete intervals during the numbered builds. In at least half, Zig compiler work must occupy at least 85% of the client's available logical CPUs and at least half a CPU on each VM in the same interval. Use isolated CPU accounting with bounded sampling times. Count ambiguous intervals as failures. Require step 2 and this check in all six builds. Keep these pilots separate from the final sample.
4. **Diagnose a rejection.** If no default size passes, run one separate pair of 1,024-program builds with Zig's explicit `-j64`. This widens the queue while leaving placement automatic. Never use it to unlock the main comparison. Keep all rejected sizes visible. A failed confirmation ends the study without choosing another sample.

## Settings

Use the same [baseline](https://github.com/ywy50/gust/commit/e84b9606fcc71e968751a863264f1da10906c3da) and [discovery build](https://github.com/ywy50/gust/commit/4b3a39732bab0bec256472e16266194f8c478abd) as before, with embedded shims, Go 1.27.5, Zig 0.17.1 and small optimization. Use normal slots, parallelism, session lifetime and automatic placement. No client throttling, artificial delays, preloading or cache clearing. Isolate checkout, client result cache and runtime. Keep the Zig global cache and real worker stores. Pair distinct input seeds 97 apart as in the earlier study, from a separate range starting at 600,000,000. Give each command a timeout, at most 12 GiB and 3,500 tasks.

Follow the [binary preparation instructions](../reports/worker-cache-discovery.md#compare-the-same-work) in a new private study directory. Set `GUST_CONFIG` to the absolute path of the four-VM gateway configuration. The [runner](../../scripts/projectcheck/sustained_test.go) checks versions, default capacity and enrollment. Each size uses seeds 600,000,000 + 211 × the zero-based step and 97 above that, in execution order. The diagnostic is step 4. Run the screen with a fresh output file.

```sh
GUST_HEADLESS_MEMORY=12G GUST_HEADLESS_TASKS=3500 scripts/headless.sh go test -timeout 2h -count=1 -v -run '^TestSustainedPilot$' ./scripts/projectcheck -args -sustained-pilot="$PWD/.scratch/cache-study"
```

`sustained.jsonl` records one verified build per line. Each position in `Placement` corresponds to a program, starting at `part0`. The letter L denotes the client and digits 1 through 4 identify anonymous worker positions. `LocalOvertakes` counts numbered local completions whose trace explicitly says they finished before a worker. The other counters cover the entire graph. A successful test means that the evidence is complete for the screen, even if every build falls short. This command cannot start the 100 pairs.

## Failure handling

| Observation | Decision |
| --- | --- |
| Missing trace, altered defaults, primary hit, retry, pass-through, wrong bytes or exit value | Stop and record the invalid attempt. |
| Insufficient useful work | Publish the counts. CPU overlap remains untested. |
| Missing CPU evidence, too short or insufficient simultaneous use | Keep the 100 pairs blocked. |
| Either version fails | Never pool the arms to claim success. |

## Implementation steps

1. Publish the conditions and a separate overview of prior costs on GitHub Pages.
2. Verify the live pilot tab, run the work screen and publish sanitized evidence for every size.
3. Implement the instrumented confirmation if the screen passes. Require checked confirmation data before enabling the full runner or publishing its results.

## Checks

Reject duplicate or missing actions, simulated placement, unrecognized workers, hits presented as compilation, combined counts across trials and a passing diagnostic used as a default. Recompute eligibility from the committed data in CI. Cross-check every installed file and program exit against plain Zig. Keep time out of correctness checks.

## Measurement

On [Bigger builds](https://ywy50.github.io/gust/?tab=sustained), **Download this pilot as CSV** exports the pilot in execution order. Client and VM columns cover numbered programs. Hits, misses, directory traffic, accepted worker action bytes and resource counters cover each entire Gust invocation. The plain reference is a correctness check. Dividing client CPU microseconds by elapsed microseconds and 32 logical CPUs gives mean occupancy of the client and child processes over the build. It cannot establish simultaneous compiler use.

Only after both versions qualify, freeze the workload for 100 new matched pairs. Use the [four phases and paired analysis](../reports/worker-cache-discovery.md#primary-comparison). Alternate which version starts each ten-pair block. Compare clean-checkout hits and misses over **all** eligible actions, plus worker-only hits, accepted work per machine, traffic, CPU, memory, median and p95 duration. Retain every pair. Recheck the first-build participation and CPU thresholds per pair. Report a missed threshold as inconclusive for sustained distribution. Shared hardware and cache history limit statistical independence.

## Out of scope

Changing scheduler policy, forcing remote placement or inferring capacity for larger fleets. The earlier direct client and this gateway differ in hardware and transport.

## Open questions

[The first pilot](../reports/sustained-compilation.md) rejected every default size. Widening the queue engaged all four workers on both versions while leaving the shares below 25%. Which stage of a worker request accounts for the client wins? Can the workers sustain simultaneous CPU use once they receive enough work?
