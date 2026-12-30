---
kind: cookbook
topic: workers on SSH hosts, containers and pods
audience: users, operators, agents
---

# Use other machines than Sortie sessions

Gust can build on any Linux x86-64 machine where it can run a command. A **provider** tells it how. [Sortie](sortie.md) is the default.

A provider only has to run a shell script on the named machine and connect its input and output. Gust uses that to install its worker, checks that the machine has the same Zig, and sends the source each job needs. Nothing has to be installed first, and no port is opened.

**Enroll only machines you trust.** They receive your source files, and their output runs on your computer.

## SSH hosts

Make sure `ssh HOST` works without a password prompt. Then enroll the hosts and check them.

```sh
GUST_PROVIDER=ssh gust workers set office-1 office-2
gust workers check
```

`gust workers set` saves the provider together with the names, so later builds need no setting.

```sh
gust zig build
```

## Containers and pods

Any command works if it contains `{name}` for the machine and `{script}` for the script. This one uses a running Docker container called `builder`.

```sh
GUST_PROVIDER='docker exec -i {name} sh -c {script}' gust workers set builder
```

This one uses Kubernetes pods.

```sh
GUST_PROVIDER='kubectl exec -i {name} -- sh -c {script}' gust workers set builder-0 builder-1
```

Keep the option that connects standard input, `-i` in both examples. Gust splits the command at spaces and starts it directly. It does not pass through a shell, so quotes, pipes and variables have no meaning. Put anything more complicated in a small script and use that as the provider.

## What a machine needs

- Linux on x86-64
- `sh`, `head`, `gzip`, `mktemp` and `sha256sum`, which nearly every image has
- Either the same official Zig as yours, or `curl`, `tar` and `xz` so that Gust can download it
- A home directory it can write to

## Behind a gateway

`--via=HOST` runs the provider's command on that SSH host instead of your computer, over one shared connection.

## Limits

One build uses one provider. Mixing several is [planned](../designs/providers.md#groups). The [distcc transport](distcc.md) for C and C++ works only with Sortie sessions.

Docker is tested with real builds in two containers of a plain Debian image without network access. Run `make containercheck` to repeat that. The complete [distribution check](fleet.md) also passes with a custom command. SSH as a provider is tested with simulated hosts only, and Kubernetes not at all. Please report what you find.
