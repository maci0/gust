---
kind: design
topic: choosing between local and remote compilation
audience: contributors
status: implemented
---

# Compile where it finishes first

## Goal

Spare machines should add capacity. They must never make a build slower than using none.

## Current behavior

The [scheduler](../../internal/fleet/route.go) has local slots and worker slots. `GUST_ROUTE=auto` fills the local slots first, opens workers in the background once those are busy, and gives each waiting action the first free slot. When the client runs out of new work, it overtakes workers that are still busy.

`auto` is the default. The [live comparison](../reports/routing.md) measured 2.3 seconds for 24 debug programs, against 32.6 seconds when every program went to a worker. With `GUST_ROUTE=remote`, every miss waits for a free worker stream. The [worker stream limit](worker-slots.md) applies to both routes.

In a [live test](../reports/sessions.md), one debug object took about 5.3 to 6.0 seconds on a reused session, mostly spent downloading 9.9 MB of output. A comparable object takes about 1.5 seconds on the client.

Zig also limits how many compilers it starts. Its `-j` option defaults to the number of CPUs. Without a higher limit, the client would never produce enough parallel work to need its workers.

## Design

### Routes

Every miss takes a **local slot** or a **worker slot**.

1. If a local slot is free, compile locally.
2. If all local slots are busy, take the first slot that becomes free, local or remote.
3. If a local slot is free and no action waits for one, also compile an action that a worker still holds. Use the result that arrives first.
4. If a worker fails during an action, compile that action in a local slot.

No action waits for a connection. A worker joins the free slots only after its session is ready, and a build that ends first abandons the connection. A worker that cannot be opened is reported once as `unavailable` and is not tried again in that build.

The route never changes the action key or the checks on the result.

### Local slots

One slot per CPU, the same limit Zig uses. A first draft assumed a quarter, because each compiler [may start several threads](../research/zig-and-scheduling.md#zig). A measurement disproved it. This table shows the median of three builds of 32 new programs on 32 hardware threads, made with the [route benchmark](../cookbook/performance.md#3-compare-complete-builds).

| Compilers at once | Debug build |
| --- | --- |
| 2 | 5.37 s |
| 4 | 3.38 s |
| 8 | 2.36 s |
| 16 | 1.82 s |
| 32, Zig's default | 1.68 s |

A lower limit would make a build with workers slower than one without. Zig does not limit memory by default, so Gust also allows at most one slot per GiB of available memory. The minimum is one.

### More parallel work

If the user gave no `-j` option and the local slots plus the enrolled workers exceed the CPU count, pass that sum to the runner. Otherwise Zig's own default is already high enough. An explicit `-j` always wins. Steps that Gust does not compile, such as tests and custom commands, share this limit in Zig. The limit must therefore not rise when the client has little memory left.

### Overtaking slow workers

Workers can be slower than the client, and large outputs take seconds to download. An action sent away near the end of a build could therefore finish last and hold everything up.

Rule 3 prevents this without predicting anything. Once the client has nothing new to start, it repeats the outstanding actions itself. At worst, such an action then finishes about when it would have without workers. The loser is stopped, and only one result is restored and saved. A waiting action always goes before a repeated one, so repeating never takes capacity from new work.

The price is some CPU time at the end of a build, on slots that would otherwise be idle. A worker that is still busy when the build ends loses its open session, and the next build opens a new one in the background.

An earlier draft predicted compile, transfer and setup times from stored history. That needed five estimates, a file per project and tuning, and could still guess wrong. It is not needed.

## Settings

| Setting | Values | Default |
| --- | --- | --- |
| `GUST_ROUTE` | `auto`, `remote` or `local` | `auto` |
| `GUST_LOCAL_JOBS` | A positive number | Calculated |

`remote` keeps today's behavior, for a laptop on battery or a busy client. `--local` still disables workers for one command.

When the client overtakes a worker, the `local` trace event gives the reason, such as `finished before gust-2`.

## Failure handling

| Event | Result |
| --- | --- |
| A worker disappears | Its action compiles in a local slot. Other workers continue |
| All workers disappear | Every action uses local slots, still within the limit |
| The build is cancelled | Waiting actions stop at once. Running compilers are ended, and no session returns to the keeper mid-message |
| A worker is slow or never answers | The client overtakes it as soon as it has a free slot |
| Little free memory when the build starts | Fewer local slots, at least one. Workers take the rest |

## Implementation steps

1. ~~Add local and worker slots to `internal/fleet`, and move the choice out of `app.compile`.~~ Done.
2. ~~Add `GUST_ROUTE` and `GUST_LOCAL_JOBS`. Select `remote` explicitly in the fleet checker.~~ Done.
3. ~~Add local-first routing with overflow, without estimates.~~ Done.
4. ~~Raise the runner's job limit when the user did not set one.~~ Done.
5. ~~Let an idle client overtake busy workers.~~ Done.
6. ~~Make `auto` the default after the live comparison.~~ Done.

Each step is a separate commit with its tests and documentation.

## Checks

- One miss with a free local slot opens no session.
- Eight misses with two local slots and four workers use all six.
- A blocked worker never delays an action that a local slot could take.
- A failed worker's action completes once, and the local limit holds.
- Cancelling at each stage leaves no process and no busy session.
- An explicit `-j`, `--local` and `GUST_WORKERS=off` behave as before.
- An idle client overtakes a worker that never answers, and the build ends without waiting for it.
- A repeated action never starts while a new one waits.
- The race detector passes with 100 simulated actions and random failures from a fixed seed.

Tests use a simulated clock and compilers that wait for a signal. None depends on real speed.

## Measurement

Compare `local`, `remote` and `auto` on the four allocated workers with 1, 4, 16 and 64 misses, small and debug outputs, and new and open sessions. Alternate the order. `auto` passes if it is no slower than the better fixed route beyond the measured noise.

## Out of scope

Racing every action on both routes, as Bazel and FASTBuild can, wastes CPU while other work is waiting. Splitting one compilation across machines is impossible with Zig's compiler, as [decision 0001](../decisions/0001-compiler-boundary.md) explains.

## Open questions

- Should a fast worker accept two actions at once? Its CPU use during the live comparison will show whether capacity is left.
