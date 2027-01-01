---
kind: cookbook
topic: measuring performance
audience: contributors, agents
---

# Measure a performance change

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
| Verified cache hits and restores | `scripts/headless.sh go test -run '^$' -bench 'Output|Verify' -benchmem ./internal/store` |
| Transfer cost | `scripts/headless.sh go test -run '^$' -bench WorkerTransfer -benchmem ./internal/worker` |
| Single compiler call | `make shimbench` |

In the store benchmark, `Noted` primes and checks a settled note before measuring hits. `Compare` removes the note to force a rehash. `Rewrite` materializes every output. See [output measurements](../reports/outputs.md).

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

## 4. Avoid common mistakes

- **Idle host:** never run concurrent benchmarks.
- **Interleave runs:** alternate versions to eliminate warmup bias.
- **State cache state:** specify cold vs warm caches.
- **Distribution:** report median, p95, and sample count.
- **Full cost:** track CPU, memory, and wire bytes alongside wall time.
- **Deterministic tests:** assert counts (sessions, compiles), never timing thresholds.

## 5. Write it down

Record results (including regressions/non-wins), setup, limits, and reproduction commands in a [report](../templates/report.md); update [hot-path.md](../designs/hot-path.md) and [plan.md](../roadmaps/plan.md). Scope every claim accurately ("42× faster scanning", not "Gust is 42× faster"). Run long measurements [in the background](../../AGENTS.md#background-work).
