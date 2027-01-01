---
kind: report
topic: connection latency and worker bootstrap costs after Gust 0.10.1
audience: contributors, operators
date: 2027-01-01
---

# Four workers shared one copy of the client binary

Four concurrent requests to save a missing patch base allocated **38,481 bytes**, down **99.86%** from 27,673,992. One request also used 99.48% fewer bytes but took 0.69 ms longer. These are allocations in one setup step. The 10,000× speed and 99% resource targets remain open for whole builds.

Separately, [queuing greetings while streams open](../designs/hot-path.md#cold-worker-setup) saved **273 ms** in the median pair of live four-worker connection checks. Both acknowledgments and toolchain verification still precede a job. The relay and compiler protocols are unchanged.

## Setup costs

Linux x86-64, Ryzen 9 7950X, Go 1.27.5, Zig 0.17.1, headless 5 GiB scopes and `GOMAXPROCS=4` for the benchmarks. Medians of five samples per revision. Ranges show wall time across those samples. The [benchmarks](../cookbook/fleet.md#measure-worker-setup) run without SSH or compiler processes.

| Operation | Median time (range) | Allocated bytes | Allocations |
| --- | ---: | ---: | ---: |
| One copy, previous | 5.13 ms (5.05–5.32) | 6,919,114 | 42 |
| One copy, shared writer | 5.81 ms (5.32–6.12) | 35,835 | 42 |
| Four requests, previous | 7.40 ms (7.30–7.45) | 27,673,992 | 171 |
| Four requests, shared writer | 6.32 ms (4.80–7.10) | 38,481 | 62 |
| Session + slot, previous | 129.4 µs (123–144) | 1,212,857 | 283 |
| Session + slot, pipelined | 129.9 µs (118–169) | 815,527 | 268 |

The copy test used the same packaged 6,910,112-byte Gust 0.10.1 executable, an empty destination on tmpfs and 12 iterations per sample. The [writer](../../internal/fleet/transport.go) checks length and SHA-256 before publishing. The benchmark verifies the resulting file outside the timer. Four simultaneous misses model direct connections. A gateway normally saves the binary before its worker sessions open.

The session benchmark opened 500 fresh worker connections per sample through an existing in-memory gateway. Both revisions transferred 2,161 bytes per operation across the gateway in both directions combined, including setup and stream closure. Allocation fell 32.8% across both peers. The latency ranges overlap. A separate earlier run after the greeting change alone measured 117.1 µs (111–226).

## Four live Sortie workers

With Zig 0.17.1, six alternating pairs of `workers check` compared the release with the greeting change alone (`653bab0`). Each run opened fresh connections through one SSH gateway, retaining compiler and binary caches after an untimed check of each executable. All four workers had to return the same compiler fingerprint. The candidate won all six pairs. Median wall time fell from 4.719 s (4.664–4.771) to 4.446 s (4.358–4.483), a 1.06× speedup. The median paired saving was 272.512 ms.

These figures exclude initial deployment. The first four-object run with the new greeting binary took 13.078 s despite four worker action hits. The release was already installed, so that sample has no matched deployment baseline. Multiple workers can still require separate binary uploads through the gateway.

## Reproduce

Use the [fleet guide](../cookbook/fleet.md#measure-worker-setup) with `2b21f2f` for the previous session benchmark and `93bdbdb` for the previous cache benchmark. Both use the 0.10.1 implementation of the measured operation. Compare with `978e03f` using the same inputs. Keep the released executable in a separate directory.

```sh
baseline=$(mktemp -d)
BINDIR="$baseline" scripts/headless.sh scripts/release-install.sh v0.10.1
GUST_BUILD_SHIM=on make build
```

For the [paired connection check](../cookbook/verification.md#compare-worker-startup), set `GUST_CONFIG` to the absolute path of a private configuration containing only the four trusted, already enrolled workers.

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py "$baseline/gust" bin/gust --samples 6 --live-workers "$GUST_CONFIG"
```
