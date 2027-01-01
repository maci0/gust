---
kind: research
topic: MSBuild compiler boundaries
audience: contributors
date: 2027-01-01
---

# Which MSBuild actions expose a native compiler?

| Primary source | Finding |
| --- | --- |
| Microsoft [dotnet msbuild](https://learn.microsoft.com/en-us/dotnet/core/tools/dotnet-msbuild) | The SDK exposes MSBuild arguments directly. `dotnet build` also normally requests restore. Preserve the selected executable and verb. |
| [Exec task](https://learn.microsoft.com/en-us/visualstudio/msbuild/exec-task) | Unix commands run through `sh`. Bare tool names can resolve via inherited `PATH`. The task interprets exit status and diagnostic text. |
| [Incremental builds](https://learn.microsoft.com/en-us/visualstudio/msbuild/incremental-builds) | Target inputs and outputs control whether MSBuild runs a task. A skipped target never reaches a compiler wrapper. |
| [Csc task](https://learn.microsoft.com/en-us/visualstudio/msbuild/csc-task) and installed SDK 11.0.100 `Roslyn/Microsoft.CSharp.Core.targets` | The SDK supplies the managed compiler location. The task accepts `CscToolPath`, `CscToolExe` and `UseSharedCompilation`. A C compiler alias cannot intercept managed compilation. |
| [SDK telemetry](https://learn.microsoft.com/en-us/dotnet/core/tools/telemetry) | Use `DOTNET_CLI_TELEMETRY_OPTOUT=1` before the first test invocation. |

On Linux amd64, SDK 11.0.100 reported MSBuild 18.12.2.53018. Two consecutive `dotnet msbuild` runs of a project with a native `Exec` target reached a temporary GCC alias once. The object matched direct GCC. The target declared its source and output. No standalone `msbuild` was installed. Windows MSBuild, MSVC and compiler-server interception remain unverified.

Two plain builds of the same broken header assigned different hexadecimal `G` codes to GCC diagnostics. The locations, diagnostic text and `MSB3073` exit report matched. The SDK's `dotnet build` also printed elapsed time with `-clp:NoSummary`. Exclude only that timing line and the generated GCC identifiers in comparisons.
