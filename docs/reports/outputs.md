---
kind: report
topic: keeping correct outputs in place
audience: contributors
date: 2027-01-01
---

# Leaving correct outputs alone

**Warm 8-binary debug builds fell from 60.8 to 10.3 ms (CPU 124→32 ms)** by leaving verified project-cache outputs untouched instead of recopying and rehashing them. Once an existing file is ≥2 s old and hashes cleanly, Gust records its metadata note and skips rewriting while metadata matches.

## One 12.6 MB output

| Step | Btrfs (client) | tmpfs (client) | ext4 (worker VM) |
| --- | ---: | ---: | ---: |
| Copy + hash | 8.3 ms | 9.7 ms | 26.4 ms |
| Reflink clone + hash | 6.7 ms | Unsupported | Unsupported |
| Hash existing file | — | 5.7 ms | 9.6 ms |
| Stat vs note | — | **0.008 ms** | 0.37 ms avg (incl. initial hash) |

In-place verification works on every filesystem; cloning is a bonus on Btrfs/XFS that falls back cleanly to copy on error (verified on ext4 VMs).

## Method & limits

Ryzen 9 7950X, Zig 0.17.1 on Btrfs (two alternating rounds × 20 builds of 8 programs via [routebench](../../scripts/routebench/main.go): 0.6.0 medians 60.6/61.0 ms vs 10.2/10.4 ms, including ~7 ms from [faster startup](startup.md); an earlier draft citing 35.4→11.2 ms accidentally ran on `/tmp` tmpfs):

```sh
mkdir -p .scratch/bench
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go test -run '^$' -bench Output -benchmem ./internal/store
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go run ./scripts/routebench --routes none --parts 8 --rounds 2 --repeat 20
```

Trust requires unchanged `(dev, ino, size, mode, mtime, ctime)` ([restore_test.go](../../internal/store/restore_test.go) tests edits, same-size/same-mtime swaps, symlinks, and deletion). Clean restores into an empty cache still read and hash every file.

## Verification allocations after 0.10.0

The [store](../../internal/store/store.go) reuses bounded scratch space while computing SHA-256. In the [80 KiB verified copy](../../internal/store/verification_test.go), allocated bytes per operation fell **99.28%**. This measures heap churn on repeated copies to a discard writer. A complete restore must also create, verify and publish files.

| Operation | Time before → after | Allocated bytes before → after | Allocations before → after |
| --- | ---: | ---: | ---: |
| Validate a lowercase digest from a set of 1,024 | 144.9 → 40.7 ns | 32 → 0 | 1 → 0 |
| Describe an 80 KiB file | 41.1 → 38.6 µs | 33,416 → 672 | 9 → 9 |
| Verify an 80 KiB copy | 34.2 → 32.0 µs | 33,136 → 240 | 8 → 5 |
| Stage a 12.6 MB output | 9.89 → 9.78 ms | 36,858 → 3,867 | 64 → 58 |
| Copy and hash a 12.6 MB file | 9.45 → 9.55 ms | 34,672 → 1,744 | 29 → 25 |
| Verify an existing 12.6 MB file | 5.77 → 5.75 ms | 35,008 → 2,184 | 30 → 28 |
| Check its settled note | 8.05 → 7.73 µs | 3,155 → 2,322 | 20 → 16 |

Go 1.27.5, Linux x86-64, Ryzen 9 7950X, `GOMAXPROCS=4`, tmpfs. Each value is the median of five runs with 500 ms per benchmark and alternating baseline order. The 12.6 MB copy used less heap but took 1.1% longer in this sample. Other workloads shared the machine. These measurements do not establish a 10,000× speedup or 99% lower overall resource usage. Fresh compiles still run Zig. Cache hits still check inputs and restore verified outputs.

To reproduce, keep the same benchmark code for both binaries. The baseline uses the v0.10.0 verification routines with the file and record helpers from the cache maintenance change so the combined store tests compile.

```sh
mkdir -p .scratch
git show bbb8903:internal/store/store.go > .scratch/base-store.go
git show v0.10.0:internal/store/restore.go > .scratch/base-restore.go
printf '%s\n' '{"Replace":{"internal/store/store.go":".scratch/base-store.go","internal/store/restore.go":".scratch/base-restore.go"}}' > .scratch/baseline-overlay.json
scripts/headless.sh go test -overlay=.scratch/baseline-overlay.json -c -o .scratch/store-reference.test ./internal/store
scripts/headless.sh go test -c -o .scratch/store-new.test ./internal/store
for build in reference new new reference reference new new reference reference new; do
    scripts/headless.sh env GOMAXPROCS=4 ".scratch/store-$build.test" -test.run '^$' -test.bench 'Output|Verify' -test.benchtime=500ms -test.benchmem || exit 1
done
```

### Complete debug builds

In two rotated rounds with Zig 0.17.1, four build jobs and eight programs, `routebench` verified the expected compile counts, no retries and the first executable's output. Medians across ten runs per repeated phase and two cold runs per build follow. Peak memory is the maximum RSS of a single process. Both builds recorded zero block writes on tmpfs.

| Phase | Wall ms before → after | Client CPU ms before → after | Peak MB before → after |
| --- | ---: | ---: | ---: |
| Cold | 1,373 → 1,577 | 6,509 → 6,744 | 205.0 → 207.5 |
| Warm | 10.2 → 9.8 | 21.2 → 20.5 | 14.2 → 14.0 |
| Restore | 82.5 → 84.0 | 177.1 → 178.7 | 14.2 → 14.0 |
| Single edit | 265.4 → 254.1 | 678.8 → 651.4 | 163.7 → 164.6 |

The warm run was 1.04× faster. Cold builds and full restores were slower. To repeat the rotated run, save a Linux x86-64 build of v0.10.0 as `.scratch/gust-v010`, then build the candidate and run both.

```sh
make build
scripts/headless.sh env GOMAXPROCS=4 go run ./scripts/routebench --routes none-4@old,none-4 --parts 8 --rounds 2 --repeat 5 --baseline .scratch/gust-v010
```

The [paired checker](../cookbook/performance.md#3-compare-complete-builds) alternated the same binaries on identical inputs, verifying every action key and all output bytes. Across 80 warm pairs per workload the four-program graph medians improved slightly. Single-object medians rose slightly. There is no consistent end-to-end speedup across workloads.

| Zig | Workload | Median ms before → after | Faster pairs |
| --- | --- | ---: | ---: |
| 0.17.1 | Four programs | 9.764 → 9.567 | 46/80 |
| 0.17.1 | One object | 5.169 → 5.308 | 36/80 |
| 0.16.0 | Four programs | 25.574 → 25.209 | 41/80 |
| 0.16.0 | One object | 5.252 → 5.289 | 41/80 |

Run the paired comparison with the same baseline and candidate.

```sh
for compiler in zig zig16; do
    scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py .scratch/gust-v010 bin/gust --zig "$compiler" --samples 80 || exit 1
done
```
