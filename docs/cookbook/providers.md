---
kind: cookbook
topic: workers on SSH hosts, containers and pods
audience: users, operators, agents
---

# Use other machines than Sortie sessions

A **provider** tells Gust how to run a shell script with connected stdin/stdout on any Linux x86-64 worker ([Sortie](sortie.md) is default). Gust bootstraps its worker, checks Zig, and sends only job inputs; no pre-install or open port is needed.

**Enroll trusted machines only**—they receive sources and return code executed locally.

## SSH hosts

Requires passwordless `ssh HOST`. `gust workers set` persists the provider so later builds need no env var:

```sh
GUST_PROVIDER=ssh gust workers set office-1 office-2
gust workers check
gust zig build
```

## Containers and pods

Any whitespace-delimited command containing `{name}` and `{script}` (keep stdin attached, e.g. `-i`; executed directly without a shell, so wrap quotes/pipes/vars in a small script):

```sh
GUST_PROVIDER='docker exec -i {name} sh -c {script}' gust workers set builder
GUST_PROVIDER='kubectl exec -i {name} -- sh -c {script}' gust workers set builder-0 builder-1
```

## What a machine needs

- Linux x86-64 and writable `$HOME`
- `sh`, `head`, `gzip`, `mktemp`, `sha256sum`
- Matching official Zig, or `curl`, `tar`, and `xz` to download it

## Behind a gateway

`--via=HOST` executes the provider command on that SSH host over one shared connection.

## Limits

One provider per build (multi-provider groups are [planned](../designs/providers.md#groups)). `distcc` over Sortie ([distcc.md](distcc.md)) supports Sortie only.

Docker is verified offline on two plain Debian containers (`make containercheck`) and custom commands pass [fleetcheck](fleet.md). SSH is tested against simulated hosts only; Kubernetes is untested.
