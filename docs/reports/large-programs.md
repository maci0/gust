---
kind: report
topic: fewer large Zig programs and automatic allocation
audience: users, contributors
date: 2027-01-02
---

# Do larger programs use more workers?

**At 16 programs the client still compiled everything.** Adding fields to each program raised the average plain Zig cost from 23.28 to 183.45 CPU seconds. Both versions also compiled all 32 large programs locally. A more expensive compiler job can keep one slot busy longer. It does not make more independent jobs ready.

## Results

These projects used fast release optimization. Each row gives seconds for one build of the same inputs on each route. The old version predates worker cache discovery. The new version can look up exact results. The historical version predates distribution itself.

| Programs | JSON fields per program | Version | Plain Zig | Historical Gust | Workers off | Automatic | New results from workers |
| ---: | ---: | --- | ---: | ---: | ---: | ---: | ---: |
| 16 | 66 | [Old](cache-discovery/observed-2-baseline.jsonl) | 3.978 | 4.282 | 4.185 | 4.099 | 0 |
| 16 | 66 | [New](cache-discovery/observed-2-candidate.jsonl) | 4.163 | 6.610 | 4.057 | 4.030 | 0 |
| 16 | 258 | [Old](cache-discovery/observed-3-baseline.jsonl) | 13.789 | 14.288 | 13.870 | 13.966 | 0 |
| 16 | 258 | [New](cache-discovery/observed-3-candidate.jsonl) | 13.620 | 14.326 | 13.663 | 13.897 | 0 |
| 32 | 258 | [Old](cache-discovery/observed-4-baseline.jsonl) | 27.179 | 31.109 | 22.311 | 28.563 | 0 |
| 32 | 258 | [New](cache-discovery/observed-4-candidate.jsonl) | 27.347 | 27.797 | 29.816 | 22.415 | 0 |

No worker compiler was observed in any of these six automatic builds. No job was reused. The new 32-program build exchanged 871 directory bytes without using a worker result. Timing varied in both directions even though all work finished locally. The observations do not establish a speedup.

## Four records in one compilation

The [single 1,024-field attempt](compilation-cost.md#calibration-for-fewer-large-programs) exceeded Zig's evaluation limit. The larger variant parses and checks four separate typed records in one executable. Each record has 256 distinct metrics, a seed and a program number. All four checks must pass. Plain Zig on the X570 host completed both calibrations and every program returned its expected value.

| Programs | Source bytes | Wall µs | CPU µs | Peak KiB | Input / output blocks |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 84,560 | 40,177,902 | 41,642,163 | 943,916 | 0 / 96 |
| 2 | 169,481 | 40,961,301 | 79,699,365 | 927,052 | 0 / 0 |

The extra program added 38.057 CPU seconds, compared with 11.063 for the single 256-metric record. This is a cost estimate on a different machine. The calibration did not involve workers.

## Setup and limits

The [same client, four VMs, compiler versions and timing controls](live-load.md#setup) were used for each full comparison. The client had 32 slots. The six supporting jobs and program dependencies were unchanged. Projects with 64 extra fields used a 12 GiB headless scope. Projects with 256 extra fields used 26 GiB to accommodate the observed compiler memory, with the same limit of 3,500 tasks. Every build used an empty local project and Gust store. Zig's global cache and worker caches persisted. All installed bytes and program exit values matched plain Zig. One run per combination is a pilot. Compare worker effects within a row only.

## Reproduce

Use the [declared workloads](cache-discovery/workloads.jsonl) and [timing commands](../designs/sustained-compilation.md#measure-the-follow-up). For trial 4 use the trial 3 command with `-live-trial=4 -live-programs=32`. For trial 5 use `-live-trial=5 -live-programs=64`. To repeat the four-record cost probe, use the [calibration command](compilation-cost.md#calibration-for-fewer-large-programs) with `-live-records=4` and each of the two program counts. The [trial 6 command](../designs/sustained-compilation.md#multiple-records-per-program) includes all four timing controls.
