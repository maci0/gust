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

[scripts/routebench/main.go](../../scripts/routebench/main.go) times generated Zig builds across routes (`plain`, `none`, `remote`, `auto`; suffix `-N` sets `-jN` or `GUST_LOCAL_JOBS=N`; `--baseline` + `@old` compares revisions), rotating order, mutating inputs per round, and verifying exact compile counts:

```sh
scripts/headless.sh go run ./scripts/routebench --routes none,remote,auto --parts 1,4,16 --rounds 3
```

`--repeat` also times unchanged, post-clean, and single-edit rebuilds, reporting CPU time, peak RSS, and bytes written. **Check `TMPDIR`'s filesystem** (tmpfs hides disk write costs):

```sh
mkdir -p .scratch/bench
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go run ./scripts/routebench --routes plain,none --parts 8 --rounds 3 --repeat 10
```

### Include Zig's own first use

By default each `routebench` sample starts a fresh project and Gust store while inheriting the compiler cache settings. Add `--fresh-global` to isolate the client Zig global cache per route and round and ignore inherited local cache overrides. That global cache survives the warm, restore and edit phases of the sample. No developer or worker cache is cleared. Compare both modes before attributing a first-use improvement to other builds.

This three-round comparison uses four jobs and rotates plain Zig, Gust 0.10.1 and the current build. The installer puts the reference executable in a temporary directory. The JSON lines preserve per-run measurements for later comparisons.

```sh
make build
baseline=$(mktemp -d)
scripts/headless.sh env BINDIR="$baseline" scripts/release-install.sh v0.10.1
scripts/headless.sh env GOMAXPROCS=4 go run ./scripts/routebench --gust "$PWD/bin/gust" --baseline "$baseline/gust" --parts 8 --routes plain-4,none-4@old,none-4 --rounds 3 --repeat 2 --fresh-global --out "$baseline/first-use.jsonl"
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
