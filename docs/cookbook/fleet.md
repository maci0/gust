---
kind: cookbook
topic: Zig fleet verification
audience: contributors, operators
---

# Verify distributed Zig builds

The [fleet checker](../../scripts/fleetcheck/main.go) tests where each action
ran and what it produced. A successful build alone could hide a local retry.
The checker compares Gust's JSON trace with the installed programs, test
results and ELF files. It runs on Linux x86-64.

## Check offline first

From the repository root, build Gust with Go 1.27.5 or newer. Use Zig 0.17.1
or 0.16.0 and the usual Linux shell tools including `gzip` and `sha256sum`.
Run the check [headlessly](headless.md).

```sh
make build
scripts/headless.sh go run ./scripts/fleetcheck
```

The default run exercises the real worker binary, compiler and protocol
through a local stand-in for `sortie exec`. Each worker has a private home
and cache. The stand-in refuses SSH and compiler downloads. The check
ignores any enrolled sessions and inherited Gust worker settings. It
copies only the [example build](../../examples/zig/build.zig) and its
`src` directory into a temporary project. Zig can still reuse its global
compiler cache on the launcher.

If Zig 0.16 is installed as `zig16`, test its build runner with two local
worker processes.

```sh
scripts/headless.sh env GUST_ZIG=zig16 go run ./scripts/fleetcheck --workers=gust-1,gust-2
```

To test an installed Gust executable, select it explicitly.

```sh
scripts/headless.sh go run ./scripts/fleetcheck --gust "$(command -v gust)"
```

## Check enrolled Sortie workers

Use trusted workers only. The live check sends fixture inputs to existing
workers and runs returned native executables locally. Workers may bootstrap
the matching toolchain. Review the current selection before using it.

```sh
scripts/headless.sh bin/gust workers list
```

Run against one to four enrolled `gust-` sessions. The command retains the
configured Sortie path and SSH host. It never launches, stops or enumerates
provider machines. Its final failure checks always use a local stand-in.

```sh
scripts/headless.sh go run ./scripts/fleetcheck --live
```

If the configuration includes these two sessions, narrow the run to them.
An unknown name fails before any worker connection.

```sh
scripts/headless.sh go run ./scripts/fleetcheck --live --workers=gust-1,gust-2
```

Use one enrolled worker to compare a single stream with four streams. Both builds use fresh action keys, verify placement and run the resulting programs. Elapsed time is reported separately from the pass conditions.

```sh
scripts/headless.sh go run ./scripts/fleetcheck --live --workers=gust-1 --compare-slots=4
```

## Check other providers

The same offline suite can reach its simulated workers by a [custom command](providers.md) with other machine names.

```sh
scripts/headless.sh go run ./scripts/fleetcheck --custom-provider
```

This one builds in two real Docker containers. It starts and removes them itself.

```sh
make containercheck
```

## Read the result

Expect a final **PASS** and exit status zero. The checker uses four
independent targets. It removes the fixture's `.zig-cache` and `zig-out`
before each graph build. The launcher and worker Gust caches survive
between phases unless a row below requests a fresh client.

| Check | Required result |
| --- | --- |
| Initial | All four actions run remotely, every selected worker participates and each native executable prints its direction. |
| Warm | All four original keys hit the client cache. The offline check also counts zero opened sessions. |
| Edit | Changing only `east.txt` produces three client hits and one remote action. Only the east executable changes its answer. |
| Tests | Four remote test binaries compile and all four tests pass locally. |
| Cross | Four remote builds for `aarch64-linux-musl` produce AArch64 ELF executables. The checker inspects them without running them. |
| Object and replay | Two fresh clients request the same object on the first worker. The second request hits the worker cache, sends zero source bytes and restores identical bytes. |
| Connect, reuse, again and reopen | Four commands with empty client caches. The offline check counts one opened session for the first three. After `workers disconnect`, the fourth opens another. |
| Auto and auto-warm | With one local slot and `GUST_ROUTE=auto`, each action completes once, on either side. The next build restores all four from the client cache. Speed decides the split, so the check does not assert it. |
| Race-new and race-hit, offline | The simulated transport changes an embedded file after planning. For both a new worker compile and a worker hit, the client rejects the outdated reply before installation or cache publication. Ordinary Zig builds the current source. |
| Original, offline | Restoring the source restores the original worker result. The discarded reply left no stale client action or installed digest directory. |
| Outage | A failed local transport triggers one local retry and a working native program. |
| Invalid | A source error during the simulated outage returns a failing compiler status and a diagnostic naming the source. |

**REMOTE** includes worker cache hits, shown separately as **W-HIT**.
**C-HIT** counts client hits. **PASS** counts requests handed back to the
original compiler. Live workers can already hold earlier
results, including on the first build. The action list records worker
assignments, which can change with scheduling. Transfer totals count uncompressed file bytes (`SENT`, `RECEIVED`) alongside total actual stream bytes (`WIRE`) for accepted actions and exclude the handshake and worker bootstrap.

Time is elapsed wall time per Gust invocation. There is no speed threshold.
The entire check has a 15-minute limit. Use `--timeout` with a Go duration
to change it. To investigate a failure, compare the failing phase with the
[CLI trace](../contracts/cli.md) and run the [local checks](verification.md).
