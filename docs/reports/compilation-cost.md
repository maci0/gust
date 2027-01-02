---
kind: report
topic: increasing useful compilation work per program
audience: users, contributors
date: 2027-01-02
---

# Did the larger programs actually take more work to compile?

**Yes.** Parsing and checking 64 additional fields per record increased plain Zig CPU time by 73% in a 128-program calibration. We will hold the next project's width at 8,192 programs to isolate the change in code per job.

## Results

One run per shape. Both produced the expected program exit values. The two builds ran on the X570 host while the other computer ran a plain Zig reference. No worker compiled either of these calibration builds.

| Measurement | Original programs | Larger programs |
| --- | ---: | ---: |
| Typed fields in each JSON record | 2 | 66 |
| Source bytes across 128 numbered programs | 57,726 | 664,064 |
| Elapsed time, µs | 6,325,221 | 11,200,700 |
| CPU time, µs | 127,521,213 | 220,881,934 |
| Peak resident memory, KiB | 205,984 | 204,372 |
| Input / output blocks | 0 / 0 | 0 / 0 |
| Exit code | 0 | 0 |

## Setup

Linux x86-64, Ryzen 9 5950X, Zig 0.17.1, small optimization, ordinary job count and a shared Zig global cache. Each calibration used a new project and seed 700,000,000. The [generator](../../scripts/projectcheck/json_workload_test.go) adds 64 typed numeric fields, parses the record, computes a weighted sum in Zig and checks that sum against an independent value generated in Go. Every program still has the same expected exit value. The check ran in a 12 GiB, 3,500-task headless scope.

## Sizing and limits

The original [plain Zig timing](cache-discovery/observed-1-baseline.jsonl) on the 7950X client used 4,954.97 CPU seconds for 8,192 programs. Applying the observed ratio of 1.732 estimates 1.048 CPU seconds per larger program. Two minutes of work for the 32 client and 16 worker logical CPUs would take approximately 5,498 programs at that cost. Keep 8,192 to compare the same number of programs and allow for variation. If the measured work runs out early, increase the count using the [follow-up plan](../designs/sustained-compilation.md#follow-up-with-measurements-on-all-five-machines).

This estimate includes build overhead. The machines have different processors. Elapsed time and the fraction delivered by workers depend on much more than CPU cost. The calibration cannot qualify a workload for the 100 pairs.

## Reproduce

Run the [plain Zig cost probe](../designs/sustained-compilation.md#increase-work-per-program) with the original and enlarged schemas. Record both command times before validating program outputs.
