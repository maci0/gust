---
kind: report
topic: local, remote and automatic routing
audience: contributors, operators
date: 2026-12-31
---

# When workers make a Zig build faster

**Automatic routing matched local-only speed on every debug test and ran ~14× faster than all-remote**, making `auto` the default.

## Method

[routebench](../../scripts/routebench/main.go) generated fresh Zig 0.17.1 programs (JSON/sort/format; zero cache hits) on a 32-thread Ryzen 9 7950X client with 4 Sortie VMs over internet, rotating routes per round and asserting exact compile counts (`none` = local only, `remote` = all-remote, `auto` = local-first overflow, `-N` = local concurrency cap).

## Debug builds

| Programs | Route | Sessions | Median | Rounds |
| ---: | --- | --- | ---: | ---: |
| 1 | `none` / `auto` | Closed | 0.88 / 0.87 s | 2 |
| 48 | `none` / `auto` | Closed | 2.25 / 2.17 s | 2 |
| 24 | `none-4` / `auto-4` / `remote` | Open | 2.79 / **2.26** / 32.56 s | 2 |

Debug outputs are ~12.6 MB (~0.5 s local compile), so download time exceeds local compilation; sub-second deltas are within 2-round noise.

## Release builds (`-Doptimize=ReleaseFast`)

Single round of 16 programs (~10 s client compile each, small output), open sessions:

| Route | Time | Local | Remote |
| --- | ---: | ---: | ---: |
| `none-4` | 51.5 s | 16 | 0 |
| `auto-4` | **37.5 s** | 12 | 4 |

**Four workers cut 27%** here (before overtaking existed, `auto-2` took 31.0 s vs `none-2` 29.7 s on 6 programs because workers took ~25 s vs client ~10 s). Workers pay off on CPU-heavy compiles with small outputs.

## Compilers on the client

3 rounds × 32 debug programs disproved capping local slots at CPUs/4, establishing 1 slot per CPU:

| Local slots | 2 | 4 | 8 | 16 | 32 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Median wall | 5.37 s | 3.38 s | 2.36 s | 1.82 s | **1.68 s** |
| Client CPU | 19.9 s | 21.2 s | 23.7 s | 26.9 s | 29.6 s |
