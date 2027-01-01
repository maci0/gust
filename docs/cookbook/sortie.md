---
kind: cookbook
topic: Sortie workers
audience: operators
---

# Distribute Zig compilations with Sortie

Gust connects to running Sortie shell sessions via `sortie exec`. The client owns the build graph, package manager, and tests; workers compile independent artifacts. Enroll only trusted workers (they receive sources and return code executed locally).

## Enroll sessions once

Reserve capacity with the fleet owner first. Launch sessions serially with the `gust-` prefix from a clean, pushed repo accessible to the provider (Sortie sends the repo identity; example assumes a no-turn keepalive service):

```sh
sortie run --backend=grok --rendezvous=gitref --no-hold -d --name gust-1 shell
```

Save and verify existing sessions (persisted per user):

```sh
gust workers set gust-1
gust workers check
```

Reach Sortie through an SSH gateway (`--via`):

```sh
GUST_SORTIE=go/bin/sortie gust --via=buildhost workers set gust-1 gust-2 gust-3 gust-4
gust workers check
```

`workers check` uploads Gust's Linux x86-64 worker and checks for a matching Zig toolchain, downloading and SHA-256-verifying pinned official 0.16.0, 0.17.0, or 0.17.1 Linux x86-64 archives (`curl`, `tar`, `xz`) if needed before accepting sources. Matching requires the same Linux x86-64 Zig distribution on the client; other clients compile locally.

## Build normally

```sh
gust --trace zig build
gust --trace zig build test
```

Local CPUs run first; workers receive overflow, and an idle client overtakes stalled remote actions. Force remote placement with `GUST_ROUTE=remote` or tune local concurrency with `GUST_LOCAL_JOBS` ([routing measurements](../reports/routing.md)). Cargo follows the same rule—[pass `-j` above local CPUs](traditional.md#cargo-and-rustc).

```sh
GUST_ROUTE=remote gust --trace zig build
```

Client hits need no network; failed workers retry on another connected worker before falling back locally. Force local execution with `gust --local zig build`.

## Keep sessions open

Verified sessions remain open for 10 idle minutes (`gust workers check` pre-opens them). Configure via `GUST_KEEPALIVE` (`off`, `1h`, etc.; see [sessions.md](../designs/sessions.md)):

```sh
gust workers list
gust workers disconnect
export GUST_KEEPALIVE=off
```

Each host runs one worker process for all its jobs, so only the first waits on `sortie exec`. Gust spreads across idle workers first, then prefers workers already holding inputs; workers cap parallel compiles to CPU count while preparing queued jobs (override with [`GUST_WORKER_SLOTS`](../contracts/configuration.md)). Unreachable workers are skipped for the rest of the build.

## Stop using workers

Clear enrollment (closes kept sessions, leaves VMs running—Sortie owns VM lifecycle):

```sh
gust workers clear
```

Run [fleet checks](fleet.md) to verify placement, outputs, and fallback. C/C++ can reuse enrolled sessions via opt-in [distcc over Sortie](distcc.md) (not enabled by Zig enrollment alone).
