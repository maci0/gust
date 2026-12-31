---
kind: report
topic: Rebrew compile-only delegation
audience: users, contributors
date: 2026-12-31
---

# Rebrew compile-only delegation

Plain Rebrew and `gust rebrew` produced byte-identical i386 COFF objects and identical compiler streams across five rounds per project. The installed Rebrew 6.169.0 driver issued one compiler command per object through a synthetic OCI frontend. The frontend validated the Docker command shape, then compiled on the host with MinGW-w64 GCC 16.2.0. It started no PE loader and used no container daemon.

## Timings

Elapsed milliseconds for all objects in each batch, on a Linux x86-64 workstation with 30 available logical CPUs. The synthetic frontend used Python 3.15.3. Gust was built with Go 1.27.5 and Zig 0.17.1. The first and repeat Gust columns are consecutive invocations with output removed each time. All batches compiled from source.

| Workload | Objects per batch | Plain median | Gust first median | Gust repeat median | Verified delegations |
| --- | ---: | ---: | ---: | ---: | ---: |
| Guild launcher C subset | 8 | 1399.6 | 1386.2 | 1365.1 | 80 |
| HolidayDecomp Win16 helper C subset | 1 | 212.4 | 206.8 | 204.4 | 10 |

| Workload | Round | Plain | Gust first | Gust repeat |
| --- | ---: | ---: | ---: | ---: |
| Guild | 1 | 1605.4 | 1536.7 | 1356.0 |
| Guild | 2 | 1462.2 | 1622.7 | 1626.5 |
| Guild | 3 | 1399.6 | 1376.4 | 1365.1 |
| Guild | 4 | 1324.3 | 1353.2 | 1335.8 |
| Guild | 5 | 1384.5 | 1386.2 | 1503.9 |
| HolidayDecomp | 1 | 213.8 | 206.8 | 196.7 |
| HolidayDecomp | 2 | 201.3 | 200.9 | 203.2 |
| HolidayDecomp | 3 | 198.8 | 204.3 | 204.4 |
| HolidayDecomp | 4 | 212.4 | 224.8 | 207.6 |
| HolidayDecomp | 5 | 218.5 | 215.0 | 204.6 |

Odd rounds ran plain, first, repeat. Even rounds ran first, repeat, plain. Each batch ran serially at `-O2` with `LC_ALL=C` and `TZ=UTC0`. Guild also used `-msse2`. The HolidayDecomp COFF probe treated Win16 API type and implicit-declaration diagnostics as warnings. This probe establishes object parity for the same host compiler, flags and source. Native Win16 compatibility requires its Watcom and Delphi toolchains.

Correctness checks verified the i386 COFF header, full bytes, stdout and stderr, one `rebrew_delegate` trace for each Gust action, a fresh compiler marker on every action and no Gust cache directory. Timings describe this sample and are never a pass condition. Gust had zero cache hits and zero remote actions.

## Coverage

The benchmark measured the locally selected committed revisions. Its local JSON records the exact revision, including the Guild commit ahead of its upstream. Source lists, private revision IDs, paths and raw diagnostics stay local.

Guild's full game CMake configuration depends on original binaries and the legacy compiler images, with additional SDK inputs for some targets. Only the launcher C subset ran here. HolidayDecomp's second C unit uses segmented Win16 extensions the COFF cross compiler rejected. The Delphi and Watcom build paths require a native-toolchain check. The benchmark therefore exercises the installed Rebrew CLI through a synthetic Docker frontend. Real Wine, Wibo, Zine, CMake graphs and unshare execution with these projects remain outside these measurements.

## Reproduce

Start the check as a bounded background task. Supply an installed Rebrew, a built Gust and an i686 MinGW-w64 GCC. Set the shell variables to the checkout, the tracked directory containing only compile inputs and one or more project-relative C sources. Use the compiler switches above for the corresponding probe. The script extracts only the selected input directory and project configuration from HEAD, verifies each pair, and prints the checkout revision and timings to local JSON.

```sh
scripts/headless.sh timeout -k 10s 180s uv run --offline --no-project scripts/rebrew-bench.py \
  --project "$project" --tree "$source_tree" --gust bin/gust --pairs 5 "$source"
```
