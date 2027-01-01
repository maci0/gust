---
kind: research
topic: locating an existing compilation result without polling the fleet
audience: contributors, operators
---

# Finding a cached result

Checked 2027-01-01 against Gust `e86ac3d`. Predicting a repeat assignment cannot establish that a worker still has the bytes.

## What the current code knows

| Source | Observation | Consequence |
| --- | --- | --- |
| [Client lookup](../../internal/app/app.go) and [action key](../../internal/zig/plan.go) | The client knows the full portable Zig action digest before dispatch. It rechecks inputs before restoring remote output. | Look up that digest. Record a location only after accepting the result. |
| [Scheduler](../../internal/fleet/schedule.go) and [placement tests](../../internal/fleet/pool_test.go) | Tied workers are ranked by known input bytes within one pool. | Knowing a worker has a source file cannot prove it has the finished object. |
| [Worker](../../internal/worker/server.go) and [store](../../internal/store/store.go) | Ordinary requests can start compilation on a miss. A valid record can reference a same-size corrupted blob. | Fetch read-only and verify every output. Asking for a copy must never authorize compilation. |
| [Relay](../../internal/relay/client.go) and [gateway](../../internal/fleet/gateway.go) | One authenticated connection carries independent streams. | Use the gateway to share location information between clients on that route. Keep direct-provider records local to the user. |
| [Large fleets](../designs/large-fleets.md) and [enrollment measurements](../reports/worker-setup.md#numeric-worker-enrollment) | Numeric ranges need no allocation per idle worker. | Preserve that property for reverse lookups by worker name. |

## Why all three checks matter

The [Remote Execution API definition](https://github.com/bazelbuild/remote-apis/blob/main/build/bazel/remote/execution/v2/remote_execution.proto) separates action results, content-addressed data and execution requests. Gust has independent worker stores. It needs to discover a location, check the current data there and separately decide whether to compile. This comparison does not imply protocol compatibility.

In an earlier experiment, reversing a pair of workers caused normal scheduling to choose another worker and upload 105 source bytes for the same object. Predicting the original worker avoided that transfer in one trial. It could not find a result held only on a different worker. In simulations, several jobs could also prefer the same worker. This rules out a preferred-worker mapping as a substitute for discovery.

## Limits to verify

The directory can be incomplete after lost publications, a reset or an out-of-band change. A worker can lose a file during selection. A client cannot infer eviction from a network interruption. Test those cases separately, including delayed reports after another client refreshes the same location.

No live fleet of millions of machines was measured. Test lookups with a fixed number of copies separately from the cost of reading many locations for one result. Measure traffic and disk work as well as client CPU and allocations.
