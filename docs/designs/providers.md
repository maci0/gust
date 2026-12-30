---
kind: design
topic: providers for any kind of machine
audience: contributors, operators
status: in progress
---

# Build on anything that can run a command

## Goal

Gust distributes work to any Linux machine it can reach: Sortie sessions, SSH hosts, Kubernetes pods, containers or cloud machines. Sortie is one provider among others, and the default.

## Current behavior

Gust reaches workers with Sortie, with SSH or with [any command from the user's configuration](../cookbook/providers.md). One file, [provider.go](../../internal/fleet/provider.go), builds the command. The [streams](../../internal/relay/stream.go), the [scheduler](../../internal/fleet/schedule.go), the worker and the cache need only its input and output. One build uses one provider so far.

## Design

### What a provider is

A provider answers one question: **how do I run this script on that machine, with its input and output connected?** The answer is a command line with two placeholders.

| Provider | Command |
| --- | --- |
| `sortie`, the default | `sortie exec {name} -- {script}` |
| `ssh` | `ssh -T -o BatchMode=yes {name} sh -c {script}`, quoted for the remote shell |
| Your own | For example `kubectl exec -i {name} -- sh -c {script}` or `docker exec -i {name} sh -c {script}` |

There is no plugin interface, library or process to install. Anything that can be started in a terminal already works as a provider. distcc has [done the same for years](../research/reaching-machines.md) with a replaceable SSH command.

`{name}` and `{script}` are each replaced inside one argument and never pass through a shell on the client. The relay receives the finished argument list, so providers also work behind a gateway.

### Groups

The [large fleet design](large-fleets.md#several-gateways) already divides machines into groups with their own gateway. A group also names its provider. One build can then use Sortie sessions, two office computers and a Kubernetes namespace together.

```json
{
  "groups": [
    {"workers": ["gust-1", "gust-2"], "via": "buildhost"},
    {"provider": "ssh", "workers": ["office-1", "office-2"]},
    {"provider": "kubectl exec -i {name} -- sh -c {script}", "workers": ["builder-0"]}
  ]
}
```

The current file with one list of workers stays valid and means one Sortie group.

### Trust

- **Providers come only from the user's own configuration.** A project can never add one, because the command decides where source code goes and runs programs on the client.
- **Sortie names keep their `gust-` prefix**, which protects unrelated sessions. Other providers accept any name that is safe as a single argument and does not begin with a dash.
- Every machine still has to prove its compiler before it receives source, whatever the provider.

### Later: existing build clusters

Companies often run a build cluster that speaks the [Remote Execution API](../research/reaching-machines.md#the-remote-execution-api), such as Buildbarn or BuildBuddy. It chooses machines itself and keeps results, so it cannot be a command. It would be a second kind of provider, one address with very many slots, next to the same local cache and checks. Decide on it after measuring how large a client without the usual gRPC library becomes.

### Later: finding and starting machines

Some fleets change size. A provider could then have a second command that lists machines, and further ones that start and stop them. Builds still never start, stop or release a machine as a side effect. That would be a separate command the user runs.

## Settings

| Setting | Meaning |
| --- | --- |
| `GUST_PROVIDER`, `provider` in the worker file | `sortie`, `ssh` or a command. `gust workers set` saves it |
| `groups` in the worker file | Planned. Machines with their provider and gateway |

## Failure handling

| Event | Result |
| --- | --- |
| The provider's program is missing | `gust doctor` names it. The build continues without that group |
| A command ends with an error | Its last words appear as the reason, as for Sortie today |
| A machine is not Linux on x86-64 | The bootstrap fails with that reason, and no source is sent |
| A placeholder is missing | The configuration is refused |

## Implementation steps

1. ~~Move the Sortie command behind a provider. Send the finished argument list to the relay.~~ Done.
2. ~~Add the `ssh` provider with quoting for the remote shell, and custom commands.~~ Done.
3. ~~Show the provider in `gust workers` and `gust doctor`, and write the cookbook.~~ Done.
4. Read groups from the worker file, so that one build can mix providers.
5. Test Kubernetes.
6. Try a small Remote Execution client against one open-source server, and decide with a written record.

## Checks

- The fleet checker runs its full offline suite with a custom command as the provider.
- One build uses three groups with different providers, and the trace proves where each action ran.
- Names and scripts with spaces, quotes, dollar signs and leading dashes reach the machine unchanged or are refused.
- A worker file inside a project is never read.
- Files from version 0.6.0 keep their meaning.

## Measurement

Compare the time to open a session with SSH, a local container and Sortie. No speed difference is expected afterwards, because all use the same streams.

## Out of scope

Plugins as shared libraries, and providers without standard input and output.

## Open questions

- Which container and Kubernetes setups can be tested automatically in CI? A local container is the first candidate.
