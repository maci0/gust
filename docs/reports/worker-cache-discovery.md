---
kind: report
topic: worker cache discovery before and after
audience: users, operators, contributors
date: 2027-01-01
---

# Worker cache discovery

The [interactive report](https://ywy50.github.io/gust/) tracks the comparison as verified batches arrive. The [directory design](../designs/result-index.md) defines the behavior under test. The earlier experiment predicting a worker from the key is excluded from the new implementation's results.

## Publish each batch

Commit only complete, verified four-phase trials in [the public data directory](cache-discovery). Keep previous observations. The [Pages workflow](../../.github/workflows/pages.yml) checks the data and builds one self-contained page when report inputs land on main. Pull requests run the same checks without publishing. Only the finished HTML goes into the deployment. A failed check leaves the previous site online. Open the live site and compare the revision, trial counts and totals with Git after each deployment.

The [Pages API](https://docs.github.com/en/rest/pages/pages#create-a-github-pages-site) and [custom workflow guide](https://docs.github.com/en/pages/getting-started-with-github-pages/using-custom-workflows-with-github-pages) were checked on 2027-01-01. The repository uses the workflow publishing source. To preview the same file locally with Node.js 22 or newer, run the checks and build the page. Open `.scratch/site/index.html` offline.

```sh
scripts/headless.sh node --test scripts/cache-report.test.mjs
scripts/headless.sh node scripts/cache-report.mjs .scratch/site
```

## Compare the same work

### Primary comparison

Run 100 numbered trials on the old binary and the same 100 trial numbers on the candidate. Each trial uses the [generated Zig project](../cookbook/verification.md#generated-zig-projects), Zig 0.17.1, eight numbered programs, eight build jobs, four client Go threads and the same four enrolled live workers. Leave automatic routing in control. Do not pin objects, manipulate worker contents, force remote compilation or discard local-only runs. Treat a trial as one observation. Individual actions share inputs and are correlated.

Measure the first checkout, a rebuild retaining the client store, a fresh checkout with a separate client store and a normal source edit. The primary metric is the fraction of eligible compiler actions restored from either cache in the **fresh-client** phase. Report the other phases separately. Check installed bytes against plain Zig and validate program exit values. Run an independent host control separately. The four live workers remain the same four even if each runs multiple jobs.

Use reproducible seeds. For each pair, vary the generator's numeric seed by 97, alternating which arm gets the higher value. The [generator](../../scripts/projectcheck/generate.go) computes values modulo 97, so paired programs have the same expected behavior and size of source text. This prevents the second version from inheriting the first version's exact numbered program keys. The remaining shared inputs and any pre-existing worker cache state can persist. Record actual initial hits. Keep the compiled baseline at `e84b960`, before the index code, and run it before the candidate. A sequential comparison remains vulnerable to changes in host load and cache history.

### Statistical interpretation

For each paired trial subtract the old hit rate from the new one. Show the distribution, median, range and wins, ties and losses. For a two-sided [exact sign test](https://itl.nist.gov/div898/software/dataplot/refman1/auxillar/signtest.htm), remove ties and double the smaller binomial tail under equal win probability, capped at one. With 100 non-tied independent pairs, at least 61 wins are needed at the 5% level. At a true win probability of 65%, power is about 83%. Ties reduce the effective sample. Always report their count. With no differences, report no evidence of a change. Shared machines, changing traffic and run order limit independence. This test is descriptive when those assumptions are uncertain. Do not generalize to all Gust users.

### Distributed comparison

In the first 34 complete baseline trials the client did every compilation despite four configured workers. A free client slot can beat gateway setup. Measure the cost of sending work to the fleet separately. Use the same four machines and four phases with `GUST_ROUTE=remote`, which sends portable jobs to workers and keeps local-only steps on the client. Use a separate seed range for this comparison. Do not assign objects to machines or prefill individual stores. Keep all trials including retries. Compare end-to-end times as well as hit rates against the automatic route. Each route has its own cache history. Forcing a route changes the experiment, so keep these figures outside the primary test.

### Controlled diagnostics

Use the same compiler, target, flags, source sizes, job limits, worker slots and starting cache contents. Build a plain Zig reference. Record exact revisions, allocation, sample count and whether the worker processes run on the test host or on separate machines. Keep private paths, hostnames, credentials and raw traces out of Git. These diagnostic cases deliberately place particular results. Do not pool them with the primary sample.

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
