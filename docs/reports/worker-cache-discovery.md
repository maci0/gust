---
kind: report
topic: worker cache discovery before and after
audience: users, operators, contributors
date: 2027-01-01
---

# Worker cache discovery

**Measurement plan, before implementation.** This page is reserved for the comparison and its downloadable, self-contained HTML5 report. The [directory design](../designs/result-index.md) defines the behavior under test. The earlier experiment predicting a worker from the key is excluded from the new implementation's results.

## Compare the same work

Use the same compiler, target, flags, source sizes, job limits, worker slots and starting cache contents. Build a plain Zig reference. Record exact revisions, allocation, sample count and whether the worker processes run on the test host or on separate machines. Keep private paths, hostnames, credentials and raw traces out of Git.

| Case | Setup | What to count |
| --- | --- | --- |
| First build | No client or worker has the new keys. | New object compilations, initial setup, indexing and transfer costs. |
| Client replay | Client retains the results. | Verified client hits, directory requests and worker contacts. |
| Only B holds both | Fresh checkout and client artifact store. List A before B. | Which machine returns each result, source uploads and duplicate compiles. |
| Both hold addition | A and B have addition. B alone has multiplication. | Hits per object, work on each worker, retries and actual compilations. Repeat with reversed job and worker order. |
| Edited source | Change one input without changing its length. | Only the affected object should need a new result. Verify new bytes against plain Zig. |
| Lost or broken copy | Evict, damage or disconnect one holder. Include a newer publication racing with an older miss. | Stale reports, surviving copies, rejected bytes and fallback. |

## Read the numbers

Count each eligible object request once. A client `hit` reuses the local result. A `remote` completion with `cached=true` reuses a worker result. A fresh local or remote compile is a result miss. Count rejected directory suggestions, retries, pass-throughs and the final link separately. A missed directory lookup followed by a normal worker hit is still a worker hit. Do not infer compilation from a worker reservation. Report actual compiler starts separately if there is a race or a retry.

Compare wall time, client CPU, peak resident memory, block I/O, requested source and output bytes, protocol bytes and worker contacts. Specify what the transport counters exclude. Show cold-path overhead and regressions as well as improvements. Present the comparison as an offline, accessible HTML5 page with labeled charts, a data table, methodology and links to the tests.

## Scale

Hold requested objects and number of copies fixed while increasing simulated enrollment from 2 to 10,000, 100,000, 1 million, 10 million, 100 million and 1 billion. Record lookup and scheduling work separately from one-time enrollment. Then vary the number of copies for a single key and put a valid copy beyond the first page. Report live host counts separately. Simulated positions are distinct from live machines.
