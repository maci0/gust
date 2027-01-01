---
kind: report
topic: native and managed MSBuild parity
audience: contributors, operators
date: 2027-01-01
---

# Mixed MSBuild outputs matched with a simulated worker

The [example](../../examples/msbuild) produced byte-identical GCC objects, native shared libraries, C# DLLs and portable PDBs. The first SDK build through Gust took **3.17 s** against **2.24 s** plain. The native compile ran on a simulated worker. The SDK and link stayed local.

## One paired run

SDK 11.0.100, GCC 16.2.1, Linux amd64 on a Ryzen 9 7950X. One MSBuild node, two logical processors exposed to .NET, shared compilation disabled. Plain first, independent SDK homes, local reference packs, empty Gust caches and one simulated worker. The checker removed `bin` and `obj` before each comparison and preserved them for a separate incremental check.

| Build | Wall ms, plain / Gust | CPU ms, plain / Gust | Peak KiB, plain / Gust | Traced bytes |
| --- | ---: | ---: | ---: | ---: |
| First `dotnet build` | 2,236 / 3,167 | 2,199 / 3,910 | 201,808 / 208,080 | 28,352,328 |
| `dotnet msbuild -restore`, client hit | 1,918 / 2,029 | 1,924 / 2,366 | 181,360 / 189,012 | 0 |
| Edit header | 1,714 / 1,933 | 1,811 / 2,262 | 180,800 / 188,672 | 2,139 |
| Absolute compiler | 1,682 / 1,735 | 1,789 / 1,832 | 183,416 / 186,728 | 0 |
| Worker unavailable | 1,871 / 2,083 | 1,958 / 2,414 | 181,768 / 189,940 | 0 |

CPU and peak RSS come from child process usage, including the simulated worker. Traced bytes count both directions for actions and outgoing tool setup, excluding bootstrap and incoming setup. The edit reused the toolchain and reduced traced traffic by 99.99% against the first upload. An unchanged build took 934 ms with no GCC events. One new compile still needs the real compiler. A hit still checks inputs and restores verified outputs. The 10,000× speed and 99% overall resource targets remain open.

## Reproduction

Run the [offline comparison](../cookbook/development.md#msbuild). The test checks a failed compile as well as successful outputs. Comparisons omit elapsed time and [per-run GCC diagnostic identifiers](../research/msbuild.md). The SDK 8.0.134 comparison also passed with installed targeting packs and an isolated SDK home per route. Standalone driver argument forwarding used a test executable. No Windows worker or remote managed compiler was tested.

## Checkout revision

On 2027-01-01, a comparison with `TMPDIR` inside the checkout crossed a documentation commit. The absolute-compiler pair produced different managed DLLs with no GCC worker events. A separate plain SDK 11.0.100 build in that directory embedded the full Git revision in `Mixed.dll`. The [fixed-revision run](sessions.md#integration-checks) passed. Keep the revision fixed for both builds or use a temporary directory outside a Git checkout.
