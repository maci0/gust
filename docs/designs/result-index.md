---
kind: design
topic: automatically finding verified worker results
audience: users, operators, contributors
status: implemented
---

# Find the worker that already has the result

**Implemented for portable Zig compilations.** When Gust needs a worker, it looks for a verified copy before paying for another compilation. A worker can hold many different results. Several workers can hold the same one. Nobody maintains an assignment list. [Automatic routing](#freshness-and-recovery) can still finish entirely on the client.

## Goal

One `gust zig build` builds the [calculator](../../examples/zig-objects). Suppose A has the compiled addition function and B has both addition and multiplication. The client has neither object. Both jobs are ready.

| What the build needs | Where a copy exists | What happens |
| --- | --- | --- |
| `mul.o`, the multiplication object file | B only | Reserve B for multiplication. B returns its verified copy. |
| `add.o`, the addition object file | A and B | Use free worker A for addition, even if the addition request arrived first in the batch. |
| `calc`, the executable | Built on your machine | Verify both files, then link them with `main.zig`. |

**Expected result: two worker hits, no source uploads and no new object compilations.** If B alone has both objects, fetch both from B, one after the other if necessary. If nobody has multiplication, reuse addition and compile only multiplication through the normal scheduler.

## Before discovery

At `e86ac3d`, [Gust checks the client first](../../internal/app/app.go). On a client miss that needs a worker, it chooses one by availability, load and known input bytes. Only the selected worker [checks its result](../../internal/worker/server.go). Another machine may already have the exact output. Repeatable placement alone cannot detect that. [Research and discarded alternative](../research/result-index.md).

## Design

### One lookup per result

The lookup key describes **the compilation**, including the verified compiler, target, flags, normalized inputs and their contents. Two files called `add.zig` can produce different keys. Moving a worker in the enrollment list does not change a key. A worker that once compiled an older revision has no special claim to a new one.

1. **Check the client.** An accepted client hit needs no worker, directory request or network connection. Local-only actions, explicitly local builds, disabled caching and empty worker lists keep their existing behavior.
2. **Find reported copies.** Look up the complete action key in the directory for the current provider and gateway. It maps each key to the workers that returned verified results. An entry is a lead. It cannot authorize code execution, a cache hit or a destination outside the current trusted enrollment.
3. **Share ready work.** Batch independent requests, give scarce copies priority and spread flexible requests across free holders. Share one successful retrieval when several callers need the same key. A request already sent cannot be reassigned in anticipation of a later job. See [scheduling and matching](scheduling.md#discover-verified-zig-results).
4. **Ask only for the result.** The chosen worker checks its current record and output bytes. This request cannot run the compiler, ask for sources or silently turn a miss into a compile. Transfer only the required outputs. Reuse existing reply validation, content verification and the client's final input checks before restoring anything.
5. **Learn automatically.** After an accepted worker result, whether newly compiled or reused, record that holder. An old or unreported object discovered by a normal worker submission becomes findable on later builds. A failed, rejected or superseded attempt must never create a positive record.

### Where the directory lives

| Route | Directory owner | What a fresh client can see |
| --- | --- | --- |
| Direct Sortie, SSH or custom provider | A private per-user directory on the client, separate from the build's `GUST_CACHE_DIR` | Locations learned by the same user on this machine for that route, including other checkouts and fresh client artifact stores. |
| Shared gateway | A private per-user directory on the gateway, reached over the existing authenticated relay | Locations learned by clients using the same gateway account and route. No new listening service or worker inventory file is required. |

Partition by a digest of the route identity, including the effective provider command, Sortie executable when relevant and gateway. Keep enrollment order out of the namespace. Validate the current enrollment independently on every use. Different providers can use the same worker name. Keep separate routes separate. Never interpret a returned name as a command.

Store only the action digest, holder identity and a unique publication version under the route. No project source, command line, credentials, compiler output or environment belongs in this directory. Treat records as private metadata. The bytes remain in each machine's normal cache. A lookup alone cannot grant trust in a worker.

The [local store](../../internal/resultindex/index.go) uses `gust/result-locations-v1` under the operating system's per-user cache directory. The route digest, two-character key prefix and full action digest select a directory. Each holder has one file named by its digest. A per-key file lock serializes writers, and atomic replacement publishes a fresh token. Losing the directory costs future hits. Deleted and unvisited results can leave stale files or empty directories on disk. There is no periodic sweep. Budget for file and directory overhead as well as the record bytes.

The [gateway exchange](../../internal/fleet/directory.go) carries the same operations on a dedicated relay stream. It needs no worker process or compiler slot. Clients close the stream when done with the pages. A failed exchange leaves normal compilation available. [Direct and relay tests](../../internal/fleet/directory_test.go) exercise the same concurrent writes, scans, stale removals and provider changes on both paths.

### Freshness and recovery

**Verify on use, even for a record just written.** There is no instant at which a distributed index can promise a worker will remain reachable or keep a file. Correctness depends on the returned data. A timer, filename or previous success cannot replace verification.

| Event | Required response |
| --- | --- |
| Worker confirms eviction, missing blob or corrupt contents | Reject the copy. Remove only that worker's matching publication version and try another holder. |
| Another build refreshed the entry during a failed fetch | Compare the version under the same write lock used to publish. A delayed failure must leave the newer record intact. |
| Worker is busy | Prefer a free holder. Allow the only holder to serve several requests in sequence within the request budget. |
| Timeout, disconnected worker, permission error or incomplete response | Skip it for this attempt. Preserve its entry because loss of connectivity does not prove eviction. |
| Removed worker, renamed provider or changed gateway | Reject any destination outside the current validated route. A different client's enrollment can still be valid. |
| Directory lost, unavailable, malformed or unwritable | Treat discovery as unavailable. Continue the ordinary build and repopulate from future verified worker responses. |
| Inputs change during retrieval | Discard the result and replan or defer to the original compiler. Never publish stale output or penalize a healthy holder for a local edit. |
| No usable copy, exhausted deadline or no report | Fall back to normal local or distributed compilation. Respect cancellation and existing retry rules. |

Make updates atomic across processes. Keep metadata operations off the scheduler lock, use bounded messages and cancellable waits, and close cursors and streams on every exit. A cold automatic gateway build can take a free local slot without starting SSH solely to look for a hit. Forced remote mode looks up locations before dispatch. A disconnected directory, an old unadvertised copy or a different direct client can cost a hit. They must never change the resulting program.

### Scale without a fleet scan

Use an inverted index. Start at the requested key and read its holders. Never enumerate unrelated workers or their caches to answer a question about one object. Partition storage by route and digest so disjoint keys can be served independently. The same interface must permit partitioning directory storage across hosts later without changing the scheduler.

| Cost | What it may grow with |
| --- | --- |
| Reading enrollment | One validation and indexing pass over explicitly supplied names. A numeric interval stays compact and membership uses suffix arithmetic. |
| Looking up an object | The requested key and the pages of that key's holder records actually examined. No request per enrolled worker. |
| Concurrent queries | Batches of up to 256 keys, initially at most 16 locations per key. Continue past the first page if it has no usable copy. Release unused cursors. These sizes control memory and wire messages, not fleet size. |
| Active scheduler state | Outstanding requests, their candidates and actual connections. An idle range of a hundred million workers must not allocate a hundred million hosts. |
| Persistent storage | Distinct reported key and worker pairs. Repeated publication replaces the previous version. Expired or lost records can cause additional work. |

Extra workers alone should not add work to a lookup. More distinct objects, more simultaneous requests and more replicas do require capacity. In the worst case every reported copy of a popular object can be stale. Continue by page within the request budget, then fall back. This bounds disruption without claiming that a reachable copy can always be located during a partition. A single gateway still has finite disk, network and CPU capacity.

## Settings

No manual assignments or per-project settings. Preserve existing worker enrollment, trust boundaries, `--local`, `--no-cache`, the local job limit, automatic overflow and the explicit remote route. Do not forward a complete checkout or launcher environment. Only the compiler inputs needed for an actual compilation can be requested.

## Failure handling

The [recovery table](#freshness-and-recovery) is part of the contract. A directory lookup is optional for correctness. A cache-only miss and an unreachable worker are distinct outcomes. Neither is a successful hit. User-visible errors, compiler arguments, tests, outputs and fallback behavior must agree with an ordinary build.

## Implementation and review

The [directory tests](../../internal/resultindex/index_test.go) cover updates and paging. The [scheduler](../../internal/fleet/discovery.go) matches verified candidates and the [two-worker checks](../reports/routing.md#two-isolated-workers) measure actual reuse. The [acceptance checks](../roadmaps/plan.md#discover-verified-zig-results) include an independent adversarial review before opening a standalone PR and a second review of the final diff before merge.

## Checks

Exercise two workers with arbitrary prior placement, reversed enrollment and reversed request order. Test unique and overlapping holders, busy workers, missing and same-size damaged blobs, toolchain and source changes, a removed worker, cancellation, concurrent refresh, stale records beyond the first page, interrupted writes, a missing directory and gateway loss. Verify identical output bytes against plain Zig. Confirm actual worker identity and **zero compiler executions on the hit path**. Verify client hits remain network-free.

Use identical logic for 2, 10,000, 100,000, 1 million, 10 million, 100 million and 1 billion simulated worker positions. These are test points, not a limit. Exercise distant holders and a compact range mixed with explicit names. Check the number of contacts and records examined, including misses. A timing threshold cannot establish correctness.

## Measurement

Compare the prior route with the new one using the [measurement plan](../reports/worker-cache-discovery.md). Count actual client hits, worker hits, compile misses, pass-throughs, retries and object compilations. Report transfer bytes, worker contacts, wall time, CPU, peak memory and storage costs with versions, sample counts and limitations. Publish a standalone HTML5 report alongside the tracked evidence. Separate live results from simulated scale and never report a prediction as a hit.

## Out of scope

The first implementation covers eligible Zig compiler results. It does not split one invocation, cache test outcomes, provision machines, migrate all old worker stores, replicate artifacts, discover unenrolled machines or introduce an always-on network service. Extending the same contract to other compiler families requires separate validation.
