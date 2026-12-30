---
kind: report
topic: File verification and compression
audience: contributors, operators
date: 2026-12-30
---

# File verification and compression

**Keep file verification and gzip in Go for these workloads.** Reading and hashing the 11.45 MB debug object took 5.81 ms in Go, 28.06 ms in baseline Zig, and 6.66 ms in Zig with hardware SHA and AVX2 enabled. The tuned result shows why a portable-only comparison would overstate the difference. Compression favored Go for large files. Reusing a Go writer cut the cost for a small source file from 37.88 to 13.55 µs.

## Measured costs

The entries below are **median / p90 microseconds per file**, including a fresh read for hashing. The p90 is the slower tail of the amortized batch estimates. Every measured process returned a verified result. Each runtime processed identical bytes.

| Input | Bytes | Hash N | Gzip N |
| --- | ---: | ---: | ---: |
| Stripped Gust executable | 4,964,512 | 7 | 7 |
| `north.o` with debug info | 11,445,824 | 3 | 3 |
| `shim.zig` | 2,945 | 4,096 | 128 |
| Zig standard library `Build.zig` | 105,333 | 319 | 128 |

### Read and verify with SHA-256

| Input | Go | Zig baseline | Zig with SHA and AVX2 |
| --- | ---: | ---: | ---: |
| Gust | 2,295 / 2,593 | 12,211 / 12,909 | 2,893 / 3,063 |
| `north.o` | 5,814 / 6,072 | 28,060 / 29,210 | 6,656 / 6,847 |
| `shim.zig` | 6.46 / 6.55 | 13.89 / 14.28 | 8.27 / 8.49 |
| `Build.zig` | 52.4 / 55.9 | 270.7 / 280.7 | 75.8 / 76.9 |

### Encode one gzip member

| Input | Go | Go writer reset | Zig baseline | Zig with SHA and AVX2 |
| --- | ---: | ---: | ---: | ---: |
| Gust | 22,315 / 23,048 | 22,212 / 22,833 | 61,813 / 64,246 | 62,175 / 64,485 |
| `north.o` | 28,229 / 28,779 | 28,356 / 28,655 | 90,989 / 96,705 | 90,636 / 94,089 |
| `shim.zig` | 37.88 / 39.71 | 13.55 / 14.75 | 33.67 / 34.27 | 31.05 / 31.46 |
| `Build.zig` | 320.2 / 342.1 | 277.6 / 281.6 | 858.0 / 872.5 | 853.5 / 872.4 |

## Estimated transfer time

At a hypothetical **100 Mbit/s**, computed milliseconds equal encode time plus wire time plus Go decode time. The two compressed columns use a fresh Go writer and baseline Zig respectively. Each gzip size was unchanged by Go writer reuse or Zig feature selection. These estimates omit SSH framing, network latency, storage and overlap between encoding and transmission. They are not live link measurements.

| Input | Go bytes | Zig bytes | Raw ms | Go ms | Zig ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| Gust | 2,420,676 | 2,270,710 | 397.2 | 236.0 | 265.9 |
| `north.o` | 2,408,171 | 2,379,092 | 915.7 | 244.7 | 306.1 |
| `shim.zig` | 1,221 | 1,152 | 0.236 | 0.153 | 0.144 |
| `Build.zig` | 28,983 | 28,355 | 8.43 | 2.93 | 3.44 |

For the object, Zig saved 29,079 wire bytes and spent an extra 63.69 ms encoding and decoding. With those medians the smaller file pays off below about 3.65 Mbit/s. For the stripped executable the crossover is about 28.7 Mbit/s. On the smallest source, Go writer reuse lowered the 100 Mbit/s estimate to 0.128 ms. These crossovers apply only to these files and this serial model.

## What the measurements cover

The [component driver](../../scripts/codecbench/main.go) calls the same [two engines](../../scripts/enginebench/CONTRACT.md) used for the scheduler comparison. These tests isolate per-file work. Production streams blobs over SSH. The benchmark measures in-memory compression, a fresh read from warm filesystem cache for each hash, and decoding into a preallocated buffer. Production time also depends on disk I/O, scheduling, SSH and the network.

- The host was a Ryzen 9 7950X running x86-64 Linux. The driver and engines shared one logical CPU. Go 1.27.5 used its default x86-64 instruction selection and `GOMAXPROCS=1`. Zig 0.17.1 used `-Osafe` with either `baseline` or `baseline+sha+avx2`. The driver checks every listed CPU for both optional features before using the tuned binary.
- For each file and operation, one untimed warm-up preceded 16 paired samples. Each pair launched one process for a single iteration and one for N+1 iterations. Subtracting within the pair and dividing by N amortizes process startup and the final write. The driver rotates engine order, alternates batch order and retains negative deltas. The tables report the median and nearest-rank p90 of those estimates. Negative or zero medians fail the run.
- Each hash iteration opens, reads and hashes the whole file. Each compression process reads the input once and uses its standard library's fastest gzip setting. Both implementations reuse output capacity. The extra Go variant also resets the compressor. Each process returns only its last result.
- The driver checks the returned digest against Go's standard SHA-256. Every gzip output must decode to exactly the original bytes with a valid trailer and no trailing data. The transfer model uses measured Go decoder times for every variant.

## Reproduce

From a Gust checkout on Linux x86-64 with Zig 0.17.1, build the stripped Gust executable and matched engines.

```sh
make engines
```

For a CPU supporting both hardware SHA and AVX2, run the full matrix on one CPU. Select a logical CPU available to your process if CPU 7 is unavailable.

```sh
scripts/headless.sh env GOMAXPROCS=1 taskset -c 7 go run ./scripts/codecbench --samples 16 --mib 32 --go-reuse --zig-tuned bin/engine-zig-tuned
```

Run the baseline comparison on hosts without the optional CPU features.

```sh
scripts/headless.sh go run ./scripts/codecbench --samples 16 --mib 32 --go-reuse
```

Pass `--json` for raw timings and input and engine digests. Pass `--mbps` to model another link or append file paths to replace the default inputs. Build paths embedded in debug data and revisions of Gust can change the exact object bytes and sizes.
