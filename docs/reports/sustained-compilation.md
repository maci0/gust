---
kind: report
topic: sustained distributed Zig compilation on four live workers
audience: users, operators, contributors
date: 2027-01-02
---

# Did a bigger Zig build keep all four workers busy?

**We could not establish that.** With the usual settings, the computer running the build used only one program compiled by a worker out of 7,680 on each version of Gust. All the other numbered programs came from the computer running the build, called the client.

We required at least 25% from workers in a single build, with a contribution from every worker. Neither version passed at any size. We stopped before measuring simultaneous compiler CPU use and ran **zero of the 100 planned pairs**. This pilot cannot tell us how much a second checkout would reuse under sustained load.

[Interactive results](https://ywy50.github.io/gust/?tab=sustained) · [Per-program evidence](cache-discovery/sustained.jsonl) · [Costs and limits](https://ywy50.github.io/gust/?tab=caveats) · [Plan published before testing](https://github.com/ywy50/gust/pull/118)

## Results

One first build per version at each size. The old version predates the worker cache directory. The new version can look up which workers already have a result. Each cell counts new programs compiled by a worker **and used by the client**.

| Programs in one build | Minimum needed | Old version | New version |
| ---: | ---: | ---: | ---: |
| [512](https://github.com/ywy50/gust/commit/76a0b95) | 128 | 0 | 0 |
| [1,024](https://github.com/ywy50/gust/commit/fc974f3) | 256 | 0 | 0 |
| [2,048](https://github.com/ywy50/gust/commit/98e7fa6) | 512 | 1 | 0 |
| [4,096](https://github.com/ywy50/gust/commit/2d0b5e9) | 1,024 | 0 | 1 |

Each build requested all four workers. When a local slot becomes free, Gust can start a second copy of a job already assigned to a worker. The traces explicitly recorded **398 jobs where the client finished first**. A worker could have spent time on a job that never counted toward the 25% requirement.

### What the workers returned and what it cost

Each build included six supporting jobs in addition to the numbered programs. All 16 cache hits on the new version were for supporting jobs. Every numbered program had new inputs. A worker can reuse a matching result from a previous build even if the client starts empty.

| Across the four default builds | Old version | New version |
| --- | ---: | ---: |
| Numbered programs compiled on the client | 7,679 | 7,679 |
| Numbered programs where the client beat a worker, included above | 205 | 193 |
| Cache hits across all jobs | 0 | 16 |
| Misses requiring a new result across all jobs | 7,704 | 7,688 |
| Bytes for accepted worker requests and replies | 1,581 | 298,581 |
| Directory bytes over the gateway | 0 | 1,536,547 |

The counters exclude setting up connections, work the client discarded and transport overhead outside Gust. The tiny old-version total reflects a single accepted worker response. It would be misleading to use that as a general network cost ratio. The [earlier 8.54× increase](worker-cache-discovery.md#clean-checkout-after-building-the-same-code) came from a different experiment on a different client, rebuilding previously compiled code.

## Setup

On 2027-01-02 a Linux x86-64 Ryzen 9 7950X client with 32 logical CPUs reached four Sortie VMs through an SSH gateway to the X570 host. Each VM reported four logical CPUs. We used [old Gust](https://github.com/ywy50/gust/commit/e84b9606fcc71e968751a863264f1da10906c3da) and [new Gust](https://github.com/ywy50/gust/commit/4b3a39732bab0bec256472e16266194f8c478abd), both built with embedded shims, Go 1.27.5 and Zig 0.17.1. The headless scope allowed 12 GiB and 3,500 tasks.

Each build compiled independent Zig programs that parse JSON in one project, using small optimization. We alternated which version ran first at each size. The paired seeds differ by 97, which changes the inputs while preserving the expected exit values. Each run used a new checkout, empty Gust client store and private sessions. Workers kept their own caches. Zig kept its global cache. We checked every installed file and program exit against a separate plain Zig build.

## Limits

The [scheduler](../research/zig-and-scheduling.md#measuring-simultaneous-compilation) initially allows up to 36 concurrent jobs here. More programs extend the queue. They leave that initial limit unchanged. The results do not isolate the effects of the queue, gateway, task length, disk or VM speed. Average use of the client's CPUs ranged from 66.54% to 72.68% over default builds. These averages include coordination and child processes. They cannot establish what all five machines did in the same second.

These are individual workload checks on shared machines. There are no repeated observations at a given size and setting from which to estimate a speedup. The work share counts programs of similar shape. It does not measure CPU seconds saved.

## Reproduce

Follow the [binary preparation and runner instructions](../designs/sustained-compilation.md#settings). The [runner](../../scripts/projectcheck/sustained_test.go) writes placements in numeric program order. The [publication checks](../../scripts/cache-sustained.test.mjs) verify the evidence before the site is built. To check the report without connecting to workers, run the offline tests and build the self-contained HTML file.

```sh
scripts/headless.sh node --test scripts/cache-*.test.mjs
scripts/headless.sh node scripts/cache-report.mjs .scratch/site
```
