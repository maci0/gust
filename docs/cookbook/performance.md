---
kind: cookbook
topic: measuring performance
audience: contributors, agents
---

# Measure a performance change

Use this whenever a change is meant to make Gust faster or lighter. It leads from a suspicion to a result others can check.

## 1. Find the real cost first

Start with a trace of a slow build. It shows the time for each action and the total.

```sh
gust --trace zig build
```

Then measure the part you suspect. These benchmarks exist:

| Question | Command |
| --- | --- |
| What does startup cost? | `scripts/headless.sh env GUST_TEST_ZIG=zig go test -run '^$' -bench Preflight -benchmem ./internal/zig` |
| How fast are sources scanned? | `scripts/headless.sh env GUST_TEST_ZIG=zig go test -run '^$' -bench Scanner -benchmem ./internal/zig` |
| What does a transfer cost? | `scripts/headless.sh go test -run '^$' -bench WorkerTransfer -benchmem ./internal/worker` |
| What does one compiler call cost? | `make shimbench` |

To see where time goes inside a benchmark, write a profile and read the top entries.

```sh
mkdir -p .scratch
scripts/headless.sh env GUST_TEST_ZIG=zig go test -run '^$' -bench Scanner -cpuprofile .scratch/cpu.out -o .scratch/zig.test ./internal/zig
go tool pprof -top .scratch/zig.test .scratch/cpu.out
```

Compare the suspect with something it cannot avoid, such as hashing the same bytes. The source scanner looked harmless until it turned out to cost [21 times more than hashing](../reports/scanner.md).

## 2. Keep the old version as a reference

Before optimizing, make sure a test compares the new result with the old one on normal, random and damaged input. A faster function that differs once is a bug.

## 3. Compare complete builds

A faster function may not make a build faster. Build the version before your change and the one after it, then compare them in alternating pairs.

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py path/to/before path/to/after --samples 80
```

The tool uses private caches, checks every cache key and output, and fails if a build did unexpected work. The [verification guide](verification.md#compare-two-gust-revisions) lists its options.

For workers, compare on the enrolled machines as well. Open a session before timing, or say that you did not.

The [route benchmark](../../scripts/routebench/main.go) times complete Zig builds on several routes. It generates the programs, changes every source before each run so that no cache can answer, rotates the order and checks that every program compiled exactly once. `plain` runs Zig without Gust, `none` uses no workers, and `remote` and `auto` are the values of `GUST_ROUTE`. A number limits the compilers on the client, so `none-8` passes `-j8` and `auto-8` sets `GUST_LOCAL_JOBS=8`.

```sh
scripts/headless.sh go run ./scripts/routebench --routes none,remote,auto --parts 1,4,16 --rounds 3
```

With `--repeat`, it also times unchanged builds, builds after deleting the project's outputs, and builds after one edit. It reports CPU time, the largest process and the bytes written. To compare with an older version, pass it as `--baseline` and add routes such as `none@old`. Projects are created in `TMPDIR`. **Check its file system**, because `/tmp` is often in memory and hides the cost of writing files.

```sh
mkdir -p .scratch/bench
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go run ./scripts/routebench --routes plain,none --parts 8 --rounds 3 --repeat 10
```

## 4. Avoid common mistakes

- **Load.** Check that the machine is idle. Never run two benchmarks at once.
- **Order.** Alternate the versions. Running one after the other measures the machine warming up.
- **Cold and warm.** State which caches were filled.
- **One lucky run.** Report the median and the slowest 5%, with the number of samples.
- **Only time.** Check CPU time, memory and transferred bytes too. A build that is 5% faster with twice the memory is a trade, not a win.
- **Tests that depend on speed.** Never fail a test because it was slow. Check counts, such as opened sessions or compiler starts.

## 5. Write it down

Create a [report](../templates/report.md) with the result, the setup, the limits and the commands. Include results that did not improve. Update the [hot path design](../designs/hot-path.md) and the [plan](../roadmaps/plan.md).

Name the exact comparison in every claim. "42 times faster scanning" is correct. "Gust is 42 times faster" would be false.

Long measurements run [in the background](../../AGENTS.md#background-work).
