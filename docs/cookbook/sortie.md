---
kind: cookbook
topic: Sortie workers
audience: operators
---

# Distribute Zig compilations with Sortie

Gust connects to running Sortie shell sessions through `sortie exec`. The host running Zig keeps the build graph, package manager and tests. Each worker compiles one independent artifact at a time. Only use workers you trust with the source files the compiler reads and with executable code returned to your computer.

## Enroll sessions once

First reserve capacity with the fleet owner. For an allocated Grok slot, start a fresh session from a clean, pushed Gust repository the provider can access. Sortie sends that repository identity to the provider. Sortie 0.51.0 includes the `gust` profile, which prepares a Linux worker with Bubblewrap. Launch one session at a time and use the `gust-` prefix. Use a no-turn keepalive service while the workers are in use.

```sh
sortie run --backend=grok --rendezvous=tailcat --no-hold --keep -d --name gust-1 gust
```

To use an existing session, save its name and check that the compiler matches. This setting applies to future builds for this user.

```sh
gust workers set gust-1
gust workers check
```

If a different machine runs Sortie, use its SSH alias with `--via`. This example assumes four enrolled sessions and Sortie in the gateway's Go binary directory.

```sh
GUST_SORTIE=go/bin/sortie gust --via=buildhost workers set gust-1 gust-2 gust-3 gust-4
gust workers check
```

The check sends Gust's Linux x86-64 worker over SSH. On the first connection, the worker checks for a matching portable Zig. It can download a pinned official 0.16.0, 0.17.0 or 0.17.1 Linux x86-64 archive using curl, tar and xz. It checks the archive SHA-256 and compares the compiler and library fingerprint with the launcher before accepting source. The current matching requirement means distributed builds need the same Linux x86-64 Zig distribution on the launcher. Other launchers can compile locally.

If a worker's archive download times out, provision the matching portable Zig distribution in `~/.cache/gust/worker/tools/<version>/` on that worker, with `zig` and `lib` side by side. Transfer only those toolchain files and confirm the fingerprint with `gust workers check` before submitting builds.

## Build normally

In a Zig project, run the usual commands under Gust. Tracing shows the destination of each action.

```sh
gust --trace zig build
gust --trace zig build test
```

Zig uses the client first. Workers join once local compiler slots fill, so a small build may never contact one. When the client runs out of new work, it can finish an action a slow worker still holds. To send every eligible compilation to a worker, set `GUST_ROUTE=remote`. Cargo follows the same rule, but starts only one compiler per CPU. [Ask it for more jobs](traditional.md#cargo-and-rustc) to use the workers.

```sh
GUST_ROUTE=remote gust --trace zig build
```

`GUST_LOCAL_JOBS` lowers your machine's share. The [routing measurements](../reports/routing.md) show when workers pay off.

A local cache hit never needs a network connection. If a worker disappears, Gust can retry on another connected worker before compiling on the launcher. To prevent remote submissions on one run, use `gust --local zig build`.

## Keep sessions open

Opening a session can take several seconds, so Gust keeps verified sessions open for the next build. They close after ten idle minutes. See which ones are open.

```sh
gust workers list
```

Checking the workers also opens their sessions, so you can run it before your first build of the day. Close them at any time.

```sh
gust workers disconnect
```

To close sessions at the end of each build, turn the feature off.

```sh
export GUST_KEEPALIVE=off
```

A longer time also works, such as `GUST_KEEPALIVE=1h`. The [design](../designs/sessions.md) explains how interrupted builds and changed workers are handled.

Each machine runs one worker process for all of its jobs, so only the first one waits for `sortie exec`. Gust spreads jobs over idle workers first, then favors workers that already hold the inputs. The worker limits simultaneous compiles to its CPU count and prepares further jobs meanwhile. Set [`GUST_WORKER_SLOTS`](../contracts/configuration.md) to change how many jobs one worker may hold.

If a machine cannot be opened, Gust leaves it alone for the rest of the build. A job that loses its connection can try another connected worker before compiling locally.

## Stop using workers

To stop using saved workers, clear the enrollment. This closes kept sessions and leaves the machines running. Sortie owns the VM lifecycle.

```sh
gust workers clear
```

See [the repeatable checks](fleet.md) to verify placement, restored outputs and local fallback.

For C and C++, [distcc over Sortie](distcc.md) can reuse these session names. It requires an explicit opt-in and a matching distcc toolchain. Zig worker enrollment alone does not enable it.
