---
kind: report
topic: compiler shim implementation
audience: contributors
date: 2026-12-30
---

# Does a Zig shim speed up Gust?

## Building Gust itself

Repeated native `make build` runs at `098fd2c` took **0.255 s instead of 4.015 s** (15.75×). Both the executable and embedded shim matched the direct build byte for byte. [The helper](../../scripts/shimcache/main.go) runs from the current Go sources, checks the Zig toolchain and imports, and uses a private store under `.zig-cache/gust-shim`. It never runs a previous Gust binary or contacts workers. A miss compiles in a fresh Zig directory. Failure returns to the [original Zig command](../../scripts/build.sh). Release versions, cross builds, compiler overrides and builds with explicit `GOFLAGS` keep the direct path.

Linux x86-64, Ryzen 9 7950X, Go 1.27.5, Zig 0.17.1, two Go threads, warm Go and Zig global caches. Medians of six interleaved samples per route on 2027-01-01 with other tests running. GNU time reports process CPU, largest process RSS and filesystem block counts.

| Development build | Wall time | CPU time | Peak RSS | Reads | Writes |
| --- | ---: | ---: | ---: | ---: | ---: |
| Compile shim directly | 4.015 s | 3.96 s | 210,598 KiB | 4,972 | 1,856 |
| Reuse verified shim | 0.255 s | 0.31 s | 38,284 KiB | 3,384 | 8 |

CPU fell 92.2%, peak RSS 81.8% and writes 99.6%. A separate first build with an empty shim store took 3.81 s versus 3.72 s directly, with CPU time up from 3.41 s to 3.87 s. One initial warm-up overlapped an instrumented build and is excluded from all figures. A fresh Go cache must also compile the helper. Changing the revision still requires Go's ordinary version stamping. The 100,000× and overall 99% targets remain open.

Run at a fixed revision in a clean Linux x86-64 worktree. An absolute Go command selects direct compilation with the same toolchain. The comparison checks both outputs after each build.

```sh
(
    set -e
    export GOMAXPROCS=2 GUST_BUILD_SHIM=on
    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    make GO="$(command -v go)" build
    sha256sum bin/gust internal/shim/generated/linux_amd64 > "$work/plain"
    make build
    sha256sum -c "$work/plain"
    for round in 1 2; do
        for mode in direct warm warm direct direct warm; do
            tool=go
            if [ "$mode" = direct ]; then tool=$(command -v go); fi
            /usr/bin/time -f "$mode %e %U %S %M %I %O" make GO="$tool" build
            sha256sum -c "$work/plain"
        done
    done
)
```

### Push and CI checks

The [workflow](../../.github/workflows/release.yml) runs the main-push engine, fleet, Zig C, project and reproducibility checks in one serial Make invocation. One build prerequisite replaces three. A separate smoke build keeps its original environment. [Tests](../../scripts/release/main_test.go) verify the target group, prerequisite count and tag exclusions. [Shim checks](../../scripts/shimcache/main_test.go) cover direct parity, import edits, corrupted records and outputs, inaccessible paths, compiler errors and wrappers. The atomic Go test profile plus an instrumented helper invocation and a failed invocation covered all 44 changed statements against `d266d59`.

The Linux amd64 [self-reproduction check](../cookbook/reproducible-builds.md#verify-reproducible-builds), `GUST_TEST_ZIG=zig make check`, `make smoke`, `make reprocheck`, `make shimcheck`, ShellCheck and actionlint passed.

PRs and main pushes reuse compiled Go packages and expire all restored test results. Tags and publication use fresh caches. In one isolated local sample, the release syntax test with an empty Go cache took 10.57 s and 21.02 CPU seconds. A repeat reported a cached test. Expiring tests before a third run produced fresh execution in 0.53 s and 0.33 CPU seconds. This excludes cache transfer and cleanup. Reproduce in a disposable Go cache.

```sh
(
    set -e
    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    export GOMAXPROCS=2 GOCACHE="$work/go"
    /usr/bin/time -f '%e %U %S %M %I %O' go test ./scripts/release -run '^TestVersionSyntax$'
    go test ./scripts/release -run '^TestVersionSyntax$'
    go clean -testcache
    /usr/bin/time -f '%e %U %S %M %I %O' go test ./scripts/release -run '^TestVersionSyntax$'
)
```

There is no repository pre-push hook here. The first four branch pushes took 1.45–1.54 s each, with no change to Git transport. Hosted CI time, cache transfer, runner availability and queue time remain unmeasured.

## Executing the shim

Compares Go vs safety-checked [Zig shim](../../internal/shim/shim.zig) under identical coordinator, cache, protocol, and outputs. (Earlier JSON-over-EOF prototype timings are invalid because unread trailing bytes caused Linux socket resets and silent local retries; the [current length-prefixed + ack protocol](../../internal/shim/protocol.go) and [protocol_test.go](../../internal/shim/protocol_test.go) fail on missing acks or retries, and both variants share the filtered pure-Zig fingerprint.)

## Reproduce

Linux x86-64, Zig 0.17.1, Go 1.27.5 (fleet mode runs locally on each [enrolled worker](../cookbook/fleet.md#check-enrolled-sortie-workers) excluding SSH):

```sh
make shimbench
scripts/headless.sh bin/shimbench --fleet -samples 20 -starts 300
GUST_TEST_ZIG=zig scripts/headless.sh go test -run '^$' -bench BenchmarkPreflight -benchmem -benchtime=24x ./internal/zig
```

## Workstation results

300 starts/shim, 24 rotated warm builds, 32-thread Linux x86-64 (medians in ms):

| Workload | Go shim | Zig shim | Standalone Zig |
| --- | ---: | ---: | ---: |
| Start, relay, exit | 1.067 | 0.278 | — |
| 4 executables (`-j4`) | 25.377 | 23.612 | 13.750 |
| 64 objects (`-j1`) | 90.698 | 58.273 | 195.985 |
| 64 objects (`-j4`) | 61.363 | 45.642 | 97.660 |
| 64 objects (`-j16`) | 60.917 | 56.355 | 57.712 |

Zig shim saved 26% on 64 objects at `-j4`; tiny 4-binary projects paid more fixed cost than standalone Zig. Warm preflight: fingerprint 51.47→2.95 ms, target query 9.46 ms, Maker lookup 5.72 ms.

## Four-core VM results

300 starts, 20 rotated warm builds per Sortie VM (Go / Zig medians in ms):

| Host | 1 call | 4 exes (`-j4`) | 64 objs (`-j4`) | 64 objs (`-j1`) | 64 objs (`-j16`) |
| --- | ---: | ---: | ---: | ---: | ---: |
| gust-1 | 1.473 / 0.254 | 25.326 / 23.926 | 82.128 / 55.760 | 119.149 / 73.349 | 240.975 / 277.894 |
| gust-2 | 1.460 / 0.255 | 25.957 / 24.271 | 81.055 / 55.123 | 118.333 / 71.630 | 229.814 / 299.942 |
| gust-3 | 1.894 / 0.326 | 29.981 / 28.100 | 102.287 / 71.509 | 143.492 / 88.042 | 275.163 / 339.629 |
| gust-4 | 1.577 / 0.268 | 27.179 / 26.228 | 88.782 / 60.695 | 119.758 / 73.852 | 218.124 / 264.126 |

Zig shim saved 30–32% at `-j4` on 64 objects; at `-j16` (oversubscribed 4 cores) Go shim won. Releases embed the Zig shim and retain Go fallback ([fleet.md](../cookbook/fleet.md)).
