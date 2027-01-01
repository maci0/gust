---
kind: report
topic: public Zig compiler pass-throughs
audience: users, contributors
date: 2027-01-01
---

# Which Zig links Gust can restore

## Linux shared library consumers

One clean [public survey](../cookbook/verification.md#survey-public-zig-projects) sample on Linux x86-64 with Zig 0.16.0 restored all eight actions across Capstone, Gifsicle and Expat. This included the five consumers that previously passed through. The existing checker verified the installed files and the library reached through each RUNPATH. The [additional check](../../scripts/zigsurvey/shared.go) requires the same loader path across cold and clean Gust builds and verifies all eight named trace events.

## Shared library links account for all 15 original passes

Four public Zig graphs produced five passes per clean rebuild. All were executables linked against a shared library. Twelve of the 15 passes across three samples came from `-rpath`. The other three came from a versioned shared object argument. These are purposefully selected dynamic builds. Their hit rates cannot predict all Zig projects.

| Argument rejected by Gust | Consumers | Timed passes | At least | Less than |
| --- | --- | ---: | ---: | ---: |
| `-rpath` | Capstone `cstool`, Expat `element_declarations`, `elements`, `outline` | 12 | 841 ms | 853 ms |
| `libgifsicle.so.1.98.0` under Zig's cache directory | `gifsicle-cli` | 3 | 583 ms | 586 ms |

The [survey](../cookbook/verification.md#survey-public-zig-projects) joins the clean rebuild's Gust JSON pass names to the unique timed compile steps in Zig's summary. Zig truncates its [per-compiler clock](../research/zig-and-scheduling.md#timing-a-delegated-action) to whole units. The table sums the resulting intervals. Dependency execution and repeated references to earlier steps contribute nothing. Parallel compiler durations may overlap. Caching a step still costs time, so the ranking cannot tell us the wall time a fix would save.

## A separate local recompile

In all three clean libffi builds the C action ran locally and Gust declined to cache it. The reported reason was a denied probe for `/proc/kmsg`. The source includes `mntent.h`, which on this client includes `paths.h`. That header defines `_PATH_KLOG` as a quoted path. The [header scanner](../../internal/zig/foreign.go) treats quoted names on preprocessor lines as potential headers, even when they are ordinary string constants. The sandbox denied access. This case needs a conservative scanner fix and remains outside the pass totals.

## Whole-build samples

Medians in milliseconds over three samples. Cold uses a new client cache. Clean deletes Zig's local cache and installed outputs while keeping Gust's cache. Each build shares the project's private Zig global tool cache. The last column counts clean client hits, local compilations and passes per sample.

| Project | Zig | Plain | Cold Gust | Clean Gust | Plain / clean | Hit / local / pass |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| [Capstone](https://github.com/allyourcodebase/capstone/tree/d4e27853155e7b52605100aa4b63ad7865cceffc) | 0.16.0 | 1951 | 2463 | 1386 | 1.41× | 1 / 0 / 1 |
| [Gifsicle](https://github.com/allyourcodebase/gifsicle/tree/76e9f4c4ecbc37bc1d42be91be6d2e571249ade9) | 0.16.0 | 1937 | 2061 | 1523 | 1.27× | 1 / 0 / 1 |
| [Expat examples](https://github.com/allyourcodebase/libexpat/tree/bc1c381c6c175e2e506b6a1c3c23e01d0795fb66) | 0.16.0 | 2067 | 2283 | 1498 | 1.38× | 1 / 0 / 3 |
| [libffi](https://github.com/allyourcodebase/libffi/tree/83c3b263ce55d3c05eebcced8c8d09d83b84c706) | 0.17.1 | 798 | 1013 | 315 | 2.53× | 0 / 1 / 0 |

Cold builds took 6–27% longer than plain Zig. The Zig 0.16 build runner still compiles the project script on clean builds. On 0.17.1 Gust can reuse this separate step even when libffi recompiles.

| Project | CPU ms, plain / cold / clean | Peak RSS KiB, plain / cold / clean | CPU saved on clean rebuild |
| --- | ---: | ---: | ---: |
| Capstone | 4300 / 5000 / 1930 | 229060 / 229076 / 228492 | 55% |
| Gifsicle | 4110 / 4080 / 2030 | 225584 / 226668 / 225292 | 51% |
| Expat examples | 3310 / 3600 / 2060 | 229116 / 228240 / 231540 | 38% |
| libffi | 1650 / 1910 / 590 | 216572 / 214492 / 97556 | 64% |

GNU time measured user and system CPU in hundredths of a second and peak single-process RSS inside the sandbox. Median block reads and writes were zero on the temporary memory filesystem, except for 16 KiB read on clean libffi builds. Observed speedups and CPU savings fall short of 10,000× and 99%. A new compilation still runs the compiler, and a hit verifies inputs and restores checked outputs. The survey adds instrumentation only.

## Survey processing cost

The [resource parser](../../scripts/zigsurvey/main.go) reads GNU time's final line directly. Against the first implementation splitting all lines, the [microbenchmark](../../scripts/zigsurvey/main_test.go) measured the following medians over three single-core runs on the same host. These synthetic compiler transcripts test reporting overhead alone.

| Steps | Split / final line ns | Speedup | Allocated bytes per call, split / final line |
| ---: | ---: | ---: | ---: |
| 8 | 573.9 / 454.2 | 1.26× | 976 / 208 |
| 256 | 4203 / 418.1 | 10.05× | 23473 / 208 |
| 10000 | 139152 / 457.7 | 304.02× | 860381 / 208 |

At 256 and 10000 steps the parser allocated over 99% fewer bytes. This optimization leaves compiler behavior unchanged. Repeat with the same single-core settings.

```sh
scripts/headless.sh go test ./scripts/zigsurvey -run '^$' -bench UsageRow -benchtime=250ms -count=3 -cpu 1
```

## Controls and reproduction

Linux x86-64, 32-thread Ryzen 9 7950X, 5 GiB headless memory limit, Go 1.27.5, Gust 0.10.0 code, two build jobs, no workers. Other checks ran on the host. The [pins and flags](../../scripts/zigsurvey/public.go) select dynamic linking and small builds, restrict Capstone to the native instruction set, and use Expat's examples step. Downloads and output validation are outside the measured build times.

The comparison checked 47 installed paths. Five executables varied across independent plain Zig builds only in the shared library cache ID in ELF `DT_RUNPATH`. For each, the [checker](../../scripts/zigsurvey/snapshot.go) validated the library bytes at the referenced path as well as every other executable byte. All other file contents, executable bits and symlink targets matched. No public executable was launched.

Run the same three-sample survey with Zig 0.17.1 as `zig` and 0.16.0 as `zig16`.

```sh
make zigsurvey ZIGSURVEY_FLAGS="--public --samples 3"
```
