---
kind: report
topic: native Bazel and Buck2 delegation
audience: users, contributors
date: 2027-01-01
---

# Native Bazel and Buck2 builds

[The offline check](../cookbook/traditional.md#bazel-and-buck2) built one C object through a Bazel genrule and a Buck2 Starlark action on Linux x86-64. Both clients retained their own scheduling and cache behavior through Gust. The result establishes delegation parity. A Gust [Remote Execution API service](../designs/providers.md#bazel-and-buck2) is still open.

The [fixture](../../scripts/nativeclients/fixture.sh) used separate native caches, two jobs, GCC, Bazel 7.6.1 in batch mode and the 2027-01-01 Buck2 release with separate project daemons. Bubblewrap isolated the network, workspace and configuration. The headless wrapper capped memory at 3 GiB and tasks at 900. The host was a shared Ryzen 9 7950X running Go 1.27.5. Each row is a single run with wall times in seconds.

| Client | Route | Cold | Warm | Header edit | Error | Cold CPU s | Cold RSS KiB |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Bazel | Plain | 8.63 | 1.44 | 1.39 | 1.43 | 5.14 | 288,940 |
| Bazel | Gust | 8.66 | 1.75 | 1.93 | 1.82 | 4.99 | 269,484 |
| Buck2 | Plain | 0.33 | 0.02 | 0.05 | 0.02 | 0.04 | 77,848 |
| Buck2 | Gust | 0.19 | 0.02 | 0.04 | 0.03 | 0.02 | 68,640 |

Cold includes extraction or daemon startup. CPU and peak RSS come from GNU time and omit work by detached daemons. Plain ran first. The samples cannot establish an acceleration or resource reduction. Neither 10,000× speed nor 99% resource savings is demonstrated. A new compilation runs the real compiler. A Gust cache hit generally verifies inputs and restores outputs, but these commands only used native caches.

Both clients reported a local action on the initial build and after the header edit. The object matched the corresponding direct GCC output byte for byte. The unchanged build retained the same object identity and modification time without another local action. Introducing a header error produced the expected diagnostic and status 1 from Bazel and 3 from Buck2 on both routes.

Each prefixed invocation emitted one `pass` event with no worker. No Gust cache was created and no worker traffic was needed. [Executable tests](../../internal/app/execution_client_test.go) also check nested wrapper removal, preservation of explicit compiler settings, credentials omitted from traces, empty arguments, signal propagation and failed launches. Live remote service behavior was not tested.
