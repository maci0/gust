---
kind: report
topic: worker cache maintenance
audience: operators, contributors
date: 2027-01-01
---

# Worker cache cleanup

The [isolated CLI test](../../internal/app/cache_worker_test.go) verified a one-worker preview and actual eviction through a simulated SSH gateway. The client and second worker retained their data. On one enrolled Sortie worker, a zero-budget preview left the subsequent usage report identical. No live eviction ran.

## Prune and report

One scan now counts remaining or previewed bytes while choosing evictions. Once the byte budget fills, older records need no decoding. The [benchmark](../../internal/store/prune_bench_test.go) compares this with v0.10.0's client prune followed by a separate usage scan. Both operated on 1,000 actions with 1,000 distinct outputs, all beyond the grace period.

| Preview target | v0.10.0 | One scan | Ratio | Allocated bytes before / after |
| --- | ---: | ---: | ---: | ---: |
| 0 bytes | 19.86 ms | 8.01 ms | 2.48× | 4,985,837 / 1,873,926 |
| 1 GiB | 22.71 ms | 19.24 ms | 1.18× | 5,095,602 / 3,175,058 |

These are five-sample medians per operation, Go 1.27.5 with four Go processors, Linux x86-64 on a shared Ryzen 9 7950X. The samples measure the storage work only. Connection time, bootstrap and actual deletion are excluded. Allocation volume fell by 62.4% and 37.7% respectively. Neither the 10,000× speed target nor the 99% resource reduction was reached. New compilation still runs the compiler. Cache hits still check inputs and restore verified outputs.

## Reproduce

From a checkout with the v0.10.0 tag, run the same benchmark in a fresh baseline directory and the current tree. A failed comparison exits nonzero. Timing is informational.

```sh
mkdir -p .scratch
baseline=$(mktemp -d .scratch/prune.XXXXXXXX)
git archive v0.10.0 | tar -xC "$baseline"
cp internal/store/prune_bench_test.go "$baseline/internal/store/"
for tree in "$baseline" .; do
    scripts/headless.sh env GOMAXPROCS=4 go -C "$tree" test ./internal/store -run '^$' -bench '^BenchmarkPruneReport$' -benchmem -benchtime=400ms -count 5 || exit 1
done
```

Follow [worker cache checks](../cookbook/fleet.md#check-worker-cache-care) to exercise the transport and verify preview safety.
