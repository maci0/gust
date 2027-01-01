---
kind: cookbook
topic: measuring performance
audience: contributors, agents
---

# Measure a performance change

## First object with empty compiler and Gust caches

On Linux x86-64, compare plain Zig, Gust 0.10.1 and a candidate from this checkout. Each first build has its own home, project, Zig global cache and Gust store. The replay deletes only the emitted object. The [benchmark](../../scripts/routebench/native_test.go) rotates all three routes, checks object bytes, compares action keys and requires a local compile followed by a hit. Each route reports medians for wall time, client CPU, largest process RSS and block writes. The overall Go `ns/op` includes all three routes, their replays and setup.

Use a multiple of three iterations to balance order. This command installs the baseline in a temporary directory and runs six rounds on each supported compiler. A populated Zig cache has different costs. See [warm comparisons](verification.md) for that case.

```sh
make build
baseline=$(mktemp -d)
scripts/headless.sh env BINDIR="$baseline" scripts/release-install.sh v0.10.1
for compiler in zig zig16; do
    scripts/headless.sh env GOMAXPROCS=4 GUST_TEST_ZIG="$compiler" go test ./scripts/routebench -run '^$' -bench '^BenchmarkNativeObject$' -benchtime=6x -timeout=8m -native-baseline="$baseline/gust" -native-candidate="$PWD/bin/gust" || exit 1
done
```

## 1. Find the real cost first

Trace a slow build for per-action and total timings:

```sh
gust --trace zig build
```

Targeted microbenchmarks:

| Question | Command |
| --- | --- |
| Startup cost | `scripts/headless.sh env GUST_TEST_ZIG=zig go test -run '^$' -bench Preflight -benchmem ./internal/zig` |
| Pure Zig and full-library fingerprints | `scripts/headless.sh env GUST_TEST_ZIG=zig go test -run '^$' -bench BuildFingerprints -benchmem ./internal/zig` |
| Source scanning | `scripts/headless.sh env GUST_TEST_ZIG=zig go test -run '^$' -bench Scanner -benchmem ./internal/zig` |
| Cold output capture | `scripts/headless.sh go test -run '^$' -bench '^BenchmarkCapture$' -benchmem ./internal/store` |
| Verified cache hits and restores | `scripts/headless.sh go test -run '^$' -bench 'Output|Verify' -benchmem ./internal/store` |
| Transfer cost | `scripts/headless.sh go test -run '^$' -bench WorkerTransfer -benchmem ./internal/worker` |
| Single compiler call | `make shimbench` |

In the store benchmark, `Noted` primes and checks a settled note before measuring hits. `Compare` removes the note to force a rehash. `Rewrite` materializes every output. See [output measurements](../reports/outputs.md).

[Capture](../../internal/store/capture_bench_test.go) rewrites the compiler output and removes the previous blob outside the timer. Each iteration checks the manifest and published bytes. `InstallCaptured` measures repeated installs while preserving the compiler's original file layout at capture. Include a real Zig executable and set `TMPDIR` to exercise the checkout filesystem.

```sh
mkdir -p .scratch/bench
scripts/headless.sh zig build-exe examples/zig/src/north.zig -femit-bin=.scratch/zig-exe
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go test -run '^$' -bench Capture -benchmem ./internal/store -args -capture-input="$PWD/.scratch/zig-exe"
```

CPU profile a benchmark:

```sh
mkdir -p .scratch
scripts/headless.sh env GUST_TEST_ZIG=zig go test -run '^$' -bench Scanner -cpuprofile .scratch/cpu.out -o .scratch/zig.test ./internal/zig
go tool pprof -top .scratch/zig.test .scratch/cpu.out
```

Compare against unavoidable work like hashing (e.g., scanning cost [21× hashing](../reports/scanner.md)).

## 2. Keep the old version as a reference

Before optimizing, test equivalence against the old implementation on normal, random, and corrupt inputs.

## 3. Compare complete builds

Compare before/after binaries in alternating pairs. The checker uses private caches and verifies every action key and output. It accepts Zig 0.17's separate `configurer` event only during graph warm-up. Every timed compile must hit. See [verification.md](verification.md#compare-two-gust-revisions) for options.

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py path/to/before path/to/after --samples 80
```

For workers, test enrolled hosts too (pre-open sessions or document cold-open).

For both Zig fingerprints on Linux x86-64, place the verified 0.10.1 executable at `.scratch/gust-v0101`. The [C object benchmark](../../scripts/ccodecheck/fingerprint_test.go) rotates plain Zig and both Gust executables. It retains Zig's global cache, starts each route with an empty project and Gust store, then checks a warm hit, a clean restore and a source edit. It compares object bytes and both Gust action keys, requires two fingerprint memos and rejects retries or pass-throughs. Use the per-phase medians and wall p95 printed by `-v`. The aggregate time includes setup and assertions.

```sh
make build
scripts/headless.sh env GUST_TEST_ZIG=zig GOMAXPROCS=4 go test -v -run '^$' ./scripts/ccodecheck -bench '^BenchmarkCObjectFingerprints$' -benchtime=12x -fingerprint-baseline="$PWD/.scratch/gust-v0101" -fingerprint-candidate="$PWD/bin/gust"
```

[scripts/routebench/main.go](../../scripts/routebench/main.go) times generated Zig builds across routes (`plain`, `none`, `remote`, `auto`; suffix `-N` sets `-jN` or `GUST_LOCAL_JOBS=N`; `--baseline` + `@old` compares revisions), rotating order, mutating inputs per round, and verifying exact compile counts:

```sh
scripts/headless.sh go run ./scripts/routebench --routes none,remote,auto --parts 1,4,16 --rounds 3
```

`--repeat` also times unchanged, post-clean, and single-edit rebuilds, reporting CPU time, peak RSS, and bytes written. **Check `TMPDIR`'s filesystem** (tmpfs hides disk write costs):

```sh
mkdir -p .scratch/bench
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go run ./scripts/routebench --routes plain,none --parts 8 --rounds 3 --repeat 10
```

### Measure cold gateway demand

Use a configuration with trusted workers behind an SSH gateway. Keep `GUST_KEEPALIVE=off` to start each route with closed sessions. Record the previous Gust binary at `.scratch/baseline`. Four independent programs and two local slots exercise the [short queue](../designs/scheduling.md#short-zig-queues-on-a-cold-gateway).

```sh
make build
scripts/headless.sh env GUST_KEEPALIVE=off go run ./scripts/routebench --baseline .scratch/baseline --parts 4 --routes auto-2@old,auto-2,none-2,plain-2 --rounds 3 --repeat 1 --out .scratch/routes.jsonl
```

In each JSON line, `workers_requested` counts distinct scheduler reservations when reported by Gust. Zero excludes even abandoned opens. Older binaries and routes without a worker pool omit it. Check `remote` for completed remote actions and `retries` for local retries. These counts cannot measure bootstrap bytes.

### Include Zig's own first use

By default each `routebench` sample starts a fresh project and Gust store while inheriting the compiler cache settings. Add `--fresh-global` to isolate the client Zig global cache per route and round and ignore inherited local cache overrides. That global cache survives the warm, restore and edit phases of the sample. No developer or worker cache is cleared. Compare both modes before attributing a first-use improvement to other builds.

This three-round comparison uses four jobs and rotates plain Zig, Gust 0.10.1 and the current build. The installer puts the reference executable in a temporary directory. The JSON lines preserve per-run measurements for later comparisons.

```sh
make build
baseline=$(mktemp -d)
scripts/headless.sh env BINDIR="$baseline" scripts/release-install.sh v0.10.1
scripts/headless.sh env GOMAXPROCS=4 go run ./scripts/routebench --gust "$PWD/bin/gust" --baseline "$baseline/gust" --parts 8 --routes plain-4,none-4@old,none-4 --rounds 3 --repeat 2 --fresh-global --out "$baseline/first-use.jsonl"
```

### Measure Maker without a project

On Linux x86-64 with direct Zig 0.17.1 and its bundled library, [BenchmarkFirstMaker](../../internal/zig/maker_test.go) gives each iteration a new Zig global cache. It times only compilation and probing of the installed build runner. The stock probe can take a minute. Keep the executable size alongside the timing.

```sh
scripts/headless.sh env GUST_TEST_ZIG=zig GOMAXPROCS=3 go test ./internal/zig -run '^$' -bench '^BenchmarkFirstMaker$' -benchtime=1x -timeout=5m
```

Run the [whole-graph comparison](#include-zigs-own-first-use) separately. To check compiler selection, project flags and exact output bytes, this test compares cold and repeated builds to a direct AArch64 Linux musl compile on both Zig versions. The foreign executables stay on disk.

```sh
for compiler in zig zig16; do
    scripts/headless.sh env GUST_TEST_ZIG="$compiler" GOMAXPROCS=3 go test ./internal/zig -run '^TestRealBuildRunner$' -v -count=1 || exit 1
done
```

### Compare native Linux linkers

[The link fixture](../../scripts/linkcheck/link_test.go) compiles the inputs once and rotates native driver links through default, LLD, mold and Wild. It requires GCC, G++, Clang, Clang++, ar, `ld.lld`, `ld.mold`, `wild` and `ld.wild` on PATH. Run the checks from the repository root. A normal Go test run checks the installed GCC default only.

```sh
scripts/headless.sh go test -v -count=1 -timeout 8m ./scripts/linkcheck -link-drivers=gcc,clang -linkers=lld,mold,wild -link-sizes=1,64,512 -link-rounds=4
```

The driver comparison keeps the default consumer for a weak external import where Wild 0.11.0 changes binding. Add `-link-raw-wild` to reproduce that mismatch. For a build with linker selection enabled, append `-link-gust="$PWD/bin/gust"` to require a selection trace and check the original linker handles the incompatible input. The timing fixture uses only object inputs. Each gets a distinct path and runs a constructor calling 128 functions. The checker verifies the total count, execution and ELF properties after each timed link.

### Worker directory costs

Run on Linux x86-64 with Go 1.27.5. The [lookup benchmark](../../internal/fleet/directory_cost_test.go) creates a private per-user directory. It times a fresh read of two action keys and their three reported copies, including resolving enrolled names. Vary numeric enrollment while keeping the copies fixed. The second experiment reads one key through its last page with up to 1,025 copies. Compare that with [matching alone](../../internal/fleet/discovery_test.go). All positions are simulated. No workers or compilers start.

```sh
GOMAXPROCS=4 scripts/headless.sh go test -count=3 -run '^TestDirectoryCostBounds$' -bench '^BenchmarkResultDirectory$' -benchtime=200x -benchmem ./internal/fleet
```

Use a warm filesystem and report heap bytes, allocations, pages and records examined per iteration. The page count includes the first batched read. A full page requires another request to find the end of the list. An actual fetch can stop earlier. Enrollment, populating the directory, network setup, worker verification, result transfers and compiler work are outside these measurements.

## 4. Avoid common mistakes

- **Idle host:** never run concurrent benchmarks.
- **Interleave runs:** alternate versions to eliminate warmup bias.
- **State cache state:** specify cold vs warm caches.
- **Distribution:** report median, p95, and sample count.
- **Full cost:** track CPU, memory, and wire bytes alongside wall time.
- **Deterministic tests:** assert counts (sessions, compiles), never timing thresholds.

## 5. Write it down

Record results (including regressions/non-wins), setup, limits, and reproduction commands in a [report](../templates/report.md); update [hot-path.md](../designs/hot-path.md) and [plan.md](../roadmaps/plan.md). Scope every claim accurately ("42× faster scanning", not "Gust is 42× faster"). Run long measurements [in the background](../../AGENTS.md#background-work).
