---
kind: report
topic: Fil-C worker placement and replay
audience: users, contributors
date: 2027-01-01
---

# Four workers compiled all 16 Fil-C objects twice

The [live check](../../scripts/cppcheck/filc-live.sh) compared 16 native C objects and 16 dependency files against plain Fil-C 0.687 musl on Linux x86-64, then changed a shared header and repeated the comparison. All 64 comparisons passed. Between those builds, deleting the outputs produced 16 client hits without any worker traffic.

## Live placement

| Pass | Compiles per worker, in enrollment order | Tool setup sent, bytes | Actions sent, bytes | Actions received, bytes |
| --- | --- | ---: | ---: | ---: |
| Fresh client store | 4, 2, 9, 1 | 311,631,384 | 60,712 | 16,720 |
| Replay | 0, 0, 0, 0 | 0 | 0 | 0 |
| Header edit | 4, 4, 5, 3 | 3,424 | 15,954 | 7,566 |

One run per pass on an AMD Ryzen 9 7950X client, GNU Make 4.4.1 with four jobs, one slot per enrolled machine, forced remote placement, no kept sessions. Each command used `filcc -g -MD`, the package's `stdfil.h`, a project header and a fixed `SOURCE_DATE_EPOCH`. The script required 16 uncached worker results on each changed build and placement on all four machines. Worker stores were retained throughout.

Tool setup counts only the outgoing compiler stream. Action counts sum both directions separately. These counters exclude process bootstrap and transport framing outside Gust. Reusing the compiler reduced outgoing setup by 99.9989%, while the two-way action traffic fell 69.6% from 77,432 to 23,520 bytes. These figures cannot establish a 99% reduction in complete transport or total resources.

## Reproduction

Follow the [compiler and live check instructions](../cookbook/traditional.md#verify-fil-c) with the pinned archives and explicitly allocated workers. A fresh action still runs the real compiler. A hit checks its inputs and restores verified outputs. This placement check alone makes no speed claim against the 10,000× target.
