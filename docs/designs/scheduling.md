---
kind: design
topic: choosing between local and remote compilation
audience: contributors
status: planned
---

# Compile where it finishes first

## Goal

Spare machines should add capacity. They must never make a build slower than using none.

## Current behavior

The [scheduler](../../internal/fleet/route.go) has local slots and worker slots. `GUST_ROUTE=auto` fills the local slots first, opens workers in the background once those are busy, and gives each waiting action the first free slot. It does not estimate times yet, so an action with a large output can still be better off waiting for the client.

The default is still `remote`: every client cache miss goes to a worker. Each worker compiles one action at a time, and further misses wait for a free worker even while the client is idle. `auto` becomes the default after the live comparison.

In a [live test](../reports/sessions.md), one debug object took about 5.3 to 6.0 seconds on a reused session, mostly spent downloading 9.9 MB of output. A comparable object takes about 1.5 seconds on the client.

Zig also limits how many compilers it starts. Its `-j` option defaults to the number of CPUs. Without a higher limit, a client with many cores never produces enough parallel work to need its workers.

## Design

### Routes

Every miss chooses between a **local slot** and a **worker slot**. The first available route that is expected to finish earliest wins.

1. If a local slot is free and nothing suggests a worker is faster, compile locally.
2. If all local slots are busy and a worker is free, estimate both finish times and take the lower one.
3. If everything is busy, wait for whichever route frees up first.
4. If a worker fails during an action, compile that action in a local slot.

No action waits for a connection. A worker joins the free slots only after its session is ready, and a build that ends first abandons the connection. A worker that cannot be opened is reported once as `unavailable` and is not tried again in that build.

The route never changes the action key or the checks on the result.

### Local slots

One slot per CPU could overload the client, because each Zig compiler may use as many threads as there are CPUs. How many it really uses [depends on the code generator](../research/zig-and-scheduling.md#zig):

- With Zig's own code generators, several threads work at once. Start with the CPU count divided by four.
- With LLVM, most of the work happens on one thread. Start with half the CPU count.

The minimum is one. Measurements have to confirm or replace both figures. Zig does not limit memory by default, so Gust also limits the count by free memory, with the peak use of recent actions as the guide.

### More parallel work

If the user gave no `-j` option and the local slots plus the enrolled workers exceed the CPU count, pass that sum to the runner. Otherwise Zig's own default is already high enough. An explicit `-j` always wins. Steps that Gust does not compile, such as tests and custom commands, share this limit in Zig. The limit must therefore not rise when the client has little memory left.

### Estimates

| Value | Source | First estimate |
| --- | --- | --- |
| Compile time | Earlier runs of the same artifact name, command and options | Median of this build, otherwise 1 second |
| Output size | Earlier result of the same artifact | Median of this build |
| Session setup | Last measured setup for this worker, or zero if a session is open | 4 seconds |
| Transfer rate | Moving average for this worker | 2 MB/s |
| Worker speed | Ratio of worker to local compile time for the same work | 1 |

`remote = wait for a worker + setup + upload + compile × speed + download`

`local = wait for a slot + compile`

A worker must be at least 30% faster to be chosen while a local slot is free. icecream uses a similar margin. It avoids sending source away for a doubtful benefit, and it can shrink once estimates prove reliable.

When several actions wait, start the one with the longest expected compile time first. Short ones fill the gaps at the end. Connecting in the background makes a retry delay after a failed connection unnecessary.

### Stored timings

One small JSON file per project directory lives in the client cache, named by the hash of the path. It holds the last few timings per artifact. A damaged or missing file means no history. The file never affects correctness.

## Settings

| Setting | Values | Default |
| --- | --- | --- |
| `GUST_ROUTE` | `auto`, `remote` or `local` | `auto` |
| `GUST_LOCAL_JOBS` | A positive number | Calculated |

`remote` keeps today's behavior, for a laptop on battery or a busy client. `--local` still disables workers for one command.

The trace adds the chosen route and its reason, such as `local slot free` or `worker 2.1 s earlier`. JSON events gain a `route_reason` field.

## Failure handling

| Event | Result |
| --- | --- |
| A worker disappears | Its action returns to the queue. Other workers continue |
| All workers disappear | Every action uses local slots, still within the limit |
| The build is cancelled | Waiting actions stop at once. Running compilers are ended, and no session returns to the keeper mid-message |
| Bad estimates | The build can be slower than ideal, never wrong. New timings replace old ones |
| Little free memory | Local slots shrink to one. Workers take the rest |

## Implementation steps

1. ~~Add local and worker slots to `internal/fleet`, and move the choice out of `app.compile`.~~ Done.
2. ~~Add `GUST_ROUTE` and `GUST_LOCAL_JOBS`. Select `remote` explicitly in the fleet checker.~~ Done.
3. ~~Add local-first routing with overflow, without estimates.~~ Done.
4. ~~Raise the runner's job limit when the user did not set one.~~ Done.
5. Record timings and add estimates.
6. Make `auto` the default after the live comparison.

Each step is a separate commit with its tests and documentation.

## Checks

- One miss with a free local slot opens no session.
- Eight misses with two local slots and four workers use all six.
- A blocked worker never delays an action that a local slot could take.
- A failed worker's action completes once, and the local limit holds.
- Cancelling at each stage leaves no process and no busy session.
- An explicit `-j`, `--local` and `GUST_WORKERS=off` behave as before.
- Damaged, missing and outdated timing files change only the route.
- The race detector passes with 100 simulated actions and random failures from a fixed seed.

Tests use a simulated clock and compilers that wait for a signal. None depends on real speed.

## Measurement

Compare `local`, `remote` and `auto` on the four allocated workers with 1, 4, 16 and 64 misses, small and debug outputs, and new and open sessions. Alternate the order. `auto` passes if it is no slower than the better fixed route beyond the measured noise.

## Out of scope

Running the same action on both routes at once, as Bazel and FASTBuild can, may shorten the end of a build but wastes CPU. Consider it only for the moment when nothing else is waiting. Splitting one compilation across machines is impossible with Zig's compiler, as [decision 0001](../decisions/0001-compiler-boundary.md) explains.

## Open questions

- How many threads does a typical Zig compilation keep busy? This sets the local slot count.
- Should a fast worker accept two actions at once? Its CPU use during the live comparison will show whether capacity is left.
