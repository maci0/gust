---
kind: report
topic: Guild full verification and Rebrew CLI delegation
audience: users, contributors
date: 2026-12-31
---

# Guild full verification and Rebrew CLI delegation

## Guild full verify acceptance

Acceptance requires paired runs of the pinned Rebrew 6.195.0 CLI, plain and through Gust, with `verify --all-targets --no-promote --dry-run --no-cache --json`. Use the configured `unshare` backend and the same authorized runner for both runs. Use the same isolated revision and metadata, equal initial compiler-object caches, the same job count and the same prepared toolchain images. No file, directory, module or library exclusions are part of this scope.

### Preflight

The local user namespace probe passed. All six configured reference binaries were present and the three legacy MSVC profiles passed Rebrew's namespace preflight against prepared image copies with Wine selected. The owner authorized the local headless Wine route with all inputs kept on the same host. No configured raw linked image was present, so `--whole-binary` had no input. Ordinary function verification uses the reference binaries directly.

| Configured target | Tracked status inventory | Tracked status covered |
| --- | ---: | ---: |
| `server.dll` | 320 | 251 |
| `Europa1400Gold_TL.exe` | 5166 | 5166 |
| `Europa1400Gold.exe` | 4578 | 4578 |
| `GildeGold.exe` | 4578 | 4578 |
| `GildeGold_TL.exe` | 4509 | 4509 |
| `server_de.dll` | 249 | 249 |

The pinned CLI returned byte-identical JSON and exit 0 for the two `status --all-targets --json` calls on an isolated archive of the tracked revision. The two `verify --target` calls also returned the same six-target listing and exit 0. These counts describe stored project status and do not measure the candidate binding selection or fresh verdicts produced by full verify.

### Full Wine runs

Plain Rebrew completed all six targets in **200.30 s**. The completed Gust retry took **165.76 s**. Both returned **exit 0** with identical summaries and **19,840 matching per-binding verdicts**. This is one completed pair on a shared workstation and does not establish a speedup.

| Target | Rows | EXACT | RELOC |
| --- | ---: | ---: | ---: |
| `server.dll` | 316 | 41 | 275 |
| `Europa1400Gold_TL.exe` | 5291 | 318 | 4973 |
| `Europa1400Gold.exe` | 4663 | 195 | 4468 |
| `GildeGold.exe` | 4662 | 195 | 4467 |
| `GildeGold_TL.exe` | 4594 | 181 | 4413 |
| `server_de.dll` | 314 | 41 | 273 |
| Total | 19840 | 971 | 18869 |

The first Gust invocation aborted during the second target after 70.84 s with exit 134 and a glibc assertion in `__pthread_mutex_cond_lock`. It produced no complete JSON report. The retry used the same runner, job count and source tree, with fresh project and PE-layout caches.

The pinned CLI used Python 3.15.2, Wine 8.0 (`8.0~repack-4`) and the configured headless unshare VC6 SP5 profiles. Both invocations ran with eight jobs, `LC_ALL=C` and `TZ=UTC0`, from the same scratch path and tracked metadata snapshot. Project caches and PE-layout caches started empty. Prepared image and helper state was shared, and OS filesystem caches were left in their normal state. The Gust retry emitted one `rebrew_delegate` event and created no Gust cache. The checked project, function, data and type metadata hashes were unchanged. No game binary was linked or executed.

On an authorized host, prepare a state directory with the isolated project under `project/` and the already prepared Rebrew image cache under `cache/`. Keep the raw reports local. The pair runner uses the same project path with an empty project cache for each invocation and checks metadata hashes before and after. Its [comparator](../../scripts/rebrew-verify-compare.py) requires every configured target, compares each binding verdict and summary, and rejects missing or wholly failed comparison results. The timer writes elapsed time separately from parity.

```sh
scripts/headless.sh timeout -k 20s 6000s scripts/rebrew-verify-pair.sh \
  "$state" bin/gust "$pinned_rebrew" wine 8
```

### Sortie comparison procedure

For the [stock client route](../cookbook/traditional.md#rebrew), set `GUST_REBREW_VERIFY_PROJECT` to a private mode-0700 snapshot. Keep its unshare project configuration intact, supply the project's fixed `SOURCE_DATE_EPOCH` and prepare the matching images and upstream action executors on trusted workers. The paired runner preserves the same build clock for both routes and rejects a saved baseline with a different clock. Older baselines require an unset clock. A failed worker result or an unmatched action start fails the placement check.

The earlier cooperative prototype used a private Guild snapshot and a Rebrew build with its own socket hook. Use `/var/tmp/gust-rebrew-project` with the first hook version, or set `compiler.gust_guest_root = true` and point `GUST_REBREW_VERIFY_PROJECT` at an ordinary snapshot with the newer hook. The common guest path keeps MSVC include paths identical across the plain and worker sandboxes. Keep reference binaries in the local snapshot. Prepare matching compiler images on the enrolled workers and run the synthetic worker smoke before a full comparison.

For repeated worker setup, use `scripts/rebrew-image-pack.sh` to archive the prepared images as `wine-images.tar.zst`. Put it beside `uv`, the Rebrew compiler module overlay `rebrew-helper.tar`, and `SHA256SUMS` for those three files. `scripts/rebrew-worker-stage.sh` sends the bundle to a named Gust worker, resumes partial transfers and invokes `scripts/rebrew-worker-setup.sh` there. Setup checks the digests, installs the pinned Rebrew and Python versions, restores the images and exposes the worker entry point in `$HOME/.local/bin`. Only compiler tooling and the prepared images go in this bundle.

The pilot Sortie VM passed the synthetic check using the admitted MSVC 6 SP5 image and Wine with a fixed build clock. Four worker actions returned five COFF objects byte-identical to the local Wine objects. The actions exercised one source, a batch and a declared project header. Changing the source or header changed its object. Each worker action had a `rebrew_remote` trace event.

```sh
GUST_WORKERS=gust-rebrew-01 scripts/headless.sh timeout 220 \
  uv run --offline --no-project scripts/rebrew-worker-smoke.py \
  --gust bin/gust --image "$image" --local-worker "$local_helper"
```

Pass a sixth argument for the Gust run's job count. The pair compares every binding and exit status, verifies unchanged metadata and requires each explicitly listed worker to return an admitted result. It records worker counts and client elapsed time, CPU time and peak RSS separately from parity.

For a repeat on the same source snapshot and pinned toolchain, `GUST_REBREW_VERIFY_BASELINE` can reference the state directory of a completed plain run. The runner checks the tracked verification metadata before reusing that report. When testing the guest-root opt-in, verify the project configuration differs only by that setting and disclose the change with the timings.

```sh
GUST_WORKERS=gust-rebrew-01 GUST_WORKER_SLOTS=4 \
  scripts/headless.sh timeout -k 20s 6000s scripts/rebrew-verify-pair.sh \
  "$state" bin/gust "$pinned_rebrew" wine 8 4
```

### One-worker Guild result

The full Wine verification matched all 19,840 binding verdicts on six targets, with exit 0 on both routes. The trial used the same pinned Rebrew 6.195.0 base, Wine 8.0 and three prepared legacy MSVC image profiles. Plain Rebrew used eight local jobs and took 91.85 seconds. Gust used four jobs and one four-core Sortie VM, taking 1,313.33 seconds. The trace recorded 646 verified worker actions and zero worker transport fallbacks. Rebrew diagnostics recorded 15 decisions to keep an action local. Both runs left the checked metadata unchanged.

The pilot established parity. Its timings capture fresh worker-side Wine invocations and one worker's capacity. The twenty-worker check uses Rebrew's [batch job override](https://github.com/maci0/rebrew/pull/151) so `-j80` reaches batch compilation as well as final verification.

A separate Guild snapshot at an ordinary checkout path used the `gust_guest_root` opt-in with `server.dll` as the selected target. Plain and Gust verification matched all 316 verdicts and exited 0. The trace recorded 62 remote compiler actions and four worker requests in flight at peak. The optional `GUST_REBREW_VERIFY_TARGET` input runs this narrower check with the same parity assertions as the all-target comparison.

### Twenty-worker Guild result

The cooperative Rebrew prototype matched all 19,840 verdicts across the six targets, with zero compile errors and exit 0 on both routes. Local Rebrew took 100.48 seconds at eight jobs; the 20 Sortie workers took 752.77 seconds at `-j80`. The trace recorded 2,174 admitted remote results across all 20 workers, between 105 and 117 per worker, and peaked at 80 in-flight requests. It recorded no worker failures. Rebrew declined 111 actions locally at the input boundary.

The run used Rebrew 6.195.0 with the compiler hook and batch-job override at `76e6e1ce7`. The large job count split batches more aggressively and worker actions used fresh Wine namespaces. This experiment demonstrates worker placement and verdict parity. The local route completed about 7.5 times sooner. Rebrew's later batch-sizing change was outside this run. The benchmark script was edited during execution and its trailing comparison did not run. The standalone comparator then passed on the two complete reports with the original exit records.

## Upstream action loopback

The upstream draft producer and executor completed headless, single-host Verify and CMake comparisons on [Rebrew PR #155](https://github.com/maci0/rebrew/pull/155) at `5546a0c8f`, with the same Rebrew code on both sides. Verify matched two exact bindings in one executor batch. The sources read a header through the project's read-only guest mount. A CMake/Ninja Release rebuild submitted three object-only compiles through Gust. The generated graph kept the project's launcher and passed `/Zm1000`. Rebrew reported accepting all three outputs and each object matched its native build byte for byte.

The runs used isolated caches, the prepared MSVC 6.0 SP5 image, Wine and a fixed build clock. The executor ran through a local Sortie stand-in. This check covers native `unshare` CMake guest-path replay on one host. Live Sortie placement and full Guild coverage remain open.

Run the check as a bounded background task. Supply matching Rebrew producer and executor code in one executable and the path to a prepared Rebrew `experimental-unshare` cache. The script copies the selected image into temporary caches and uses local transport. The `--cmake` check requires CMake and Ninja.

```sh
scripts/headless.sh timeout -k 10s 220s uv run --offline --no-project scripts/rebrew-action-check.py \
  --gust bin/gust --rebrew "$rebrew" --prepared "$prepared_cache" --cmake
```

## Installed CLI parity

The pinned schema enumerated 242 commands. The [CLI checker](../../scripts/rebrew-cli-check.py) compared that schema, the root help page, 41 root command pages and 236 nested command pages. Stdout, stderr and exit status matched for all 278 help pages, version output and two root/nested parse failures. Only help and schema were used for commands that can mutate files, start servers or contact services.

```sh
scripts/headless.sh timeout -k 10s 240s uv run --offline --no-project scripts/rebrew-cli-check.py \
  --gust bin/gust --rebrew "$pinned_rebrew"
```

## Ancillary compile-only probe

These synthetic COFF measurements exercise the driver process boundary. Full Guild verification is the acceptance workload.

Plain Rebrew and `gust rebrew` produced byte-identical i386 COFF objects and identical compiler streams across five rounds per project. The installed Rebrew 6.169.0 driver issued one compiler command per object through a synthetic OCI frontend. The frontend validated the Docker command shape, then compiled on the host with MinGW-w64 GCC 16.2.0. It started no PE loader and used no container daemon.

### Timings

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

### Coverage

The benchmark measured the locally selected committed revisions. Its local JSON records the exact revision, including the Guild commit ahead of its upstream. Source lists, private revision IDs, paths and raw diagnostics stay local.

Guild's full game CMake configuration depends on original binaries and the legacy compiler images, with additional SDK inputs for some targets. Only the launcher C subset ran here. HolidayDecomp's second C unit uses segmented Win16 extensions the COFF cross compiler rejected. The Delphi and Watcom build paths require a native-toolchain check. The benchmark therefore exercises the installed Rebrew CLI through a synthetic Docker frontend. Real Wine, Wibo, Zine, CMake graphs and unshare execution with these projects remain outside these measurements.

### Reproduce

Start the check as a bounded background task. Supply an installed Rebrew, a built Gust and an i686 MinGW-w64 GCC. Set the shell variables to the checkout, the tracked directory containing only compile inputs and one or more project-relative C sources. Use the compiler switches above for the corresponding probe. The script extracts only the selected input directory and project configuration from HEAD, verifies each pair, and prints the checkout revision and timings to local JSON.

```sh
scripts/headless.sh timeout -k 10s 180s uv run --offline --no-project scripts/rebrew-bench.py \
  --project "$project" --tree "$source_tree" --gust bin/gust --pairs 5 "$source"
```

## Stock runtime boundary

The stock Rebrew 6.195.0 OCI frontend is reachable from both `gust rebrew verify` and `gust cmake`. The synthetic probe gives stock Rebrew a private OCI frontend on PATH and selects its Docker backend in the fixture environment. The frontend compiles only generated C inputs with i686 MinGW-w64 GCC. Plain and Gust-prefixed commands each produced two exact Verify verdicts from one two-file OCI batch and a byte-identical CMake COFF object. The CMake check also asserts that the project's own compiler launcher ran.

The fixture repeats the checks for stock Rebrew's Zine and Wine OCI command shapes with synthetic execution. It exercises OCI selection, batching, the Verify image ID and receipt, and the generated CMake toolchain. The Wine frontend checks with nonblocking `flock` that Rebrew holds the prefix initialization lock at `wineboot` and both prefix locks during CMake compiles. The shared lock serializes compiler submissions using the same prefix before they reach a worker adapter.

Guild uses Rebrew's native `unshare` backend, which invokes its own helper and bypasses the OCI frontend. Production interception, equivalent local fallback, real Wine and Sortie execution, and full Guild parity over stock Rebrew remain open.

Install stock Rebrew 6.195.0, i686 MinGW-w64 GCC or Clang with the i686 Windows GNU target, CMake, Ninja and uv. Set `REBREW` to the pinned executable if it is outside PATH. Run this check in the background.

```sh
make rebrew-stock-check
```

## Stock unshare loopback

On 2027-01-01, the [same check](../../scripts/rebrew_stock_unshare.py) exercised stock 6.195.0's `unshare` dispatch with a synthetic image manifest, a native Clang i686 COFF compiler in place of the sandbox executor and two local Sortie stand-ins. It ran no Wine, PE code, container or VM. The project and installed Rebrew files stayed unchanged. The CMake build reused a plain, already configured Ninja Release graph.

- Plain Verify and Gust both returned two exact verdicts in one batch. A damaged digest on one returned object forced one complete local retry. The checker clears the private project cache between runs because `--no-cache` alone still allowed a run with verdicts and no compiler invocation.
- CMake ran its own compiler launcher twice. Both workers reached a barrier before either could return. Their i386 COFF objects matched plain builds byte for byte. Changing a shared header changed both objects and matched a fresh plain comparison. Both disconnected workers triggered local retries that also matched.
- With one busy slot, Gust reported one confirmed remote result and one unassigned fallback. A header change after both workers read the old bytes forced two native retries. Gust reported two fallbacks and zero remote successes, and both objects matched the updated plain build.
- [Offline tests](../../internal/rebrewcompile/stock_test.py) cover unsafe or unknown flags, changed, ambiguous and symlinked headers, existing objects, damaged results and rollback after a second output races with publication.
- With jq and GNU time installed, the [paired Verify runner](../../scripts/rebrew-verify-pair.sh) also passed a one-worker all-target comparison on the generated fixture. It rejected reuse after a one-second change to the build clock and detected an injected fallback alongside a successful remote result.

One sample on a shared Linux x86-64 host with Go 1.27.5, Python 3.15.2, Clang 23.1.7, CMake 4.5.2 and Ninja 1.13.2. Each comparison used two jobs, the same generated project, empty project caches and a fixed clock. CPU includes local worker stand-ins. Times in seconds are descriptive.

| Operation | Plain wall | Gust wall | Plain CPU | Gust CPU | Plain wall / Gust wall |
| --- | ---: | ---: | ---: | ---: | ---: |
| Verify batch | 0.734 | 0.718 | 0.643 | 0.631 | 1.02× |
| CMake clean objects | 0.108 | 0.194 | 0.208 | 0.337 | 0.56× |
| CMake after header edit | 0.118 | 0.198 | 0.221 | 0.346 | 0.60× |

The best observed CPU reduction was 1.9%. Neither the 10,000× speed target nor the 99% resource target was met. A fresh compilation still runs the compiler, and any cache hit must check inputs and restore verified outputs. This small local fixture establishes dispatch and retry behavior only. MSVC object parity, live Sortie placement and six-target Guild parity on the stock route remain unverified.
