---
kind: design
topic: Rebrew command and compiler boundary
audience: contributors
status: implemented
---

# Rebrew command and compiler boundary

## Command

`gust rebrew ARGS` resolves installed Rebrew on PATH, then replaces Gust with it in the same Unix process. Preserve argv after the command name, cwd, environment, file descriptors, signals and exit status. Rebrew and CMake retain their own configuration, compiler selections and sandbox lifecycle. Gust's optional trace records delegation.

## Compiler eligibility

Even `build driver cl` can select different images or runners, interpret response files and read mounts or generated inputs that are invisible to the outer invocation. A future integration needs a Rebrew-owned action descriptor with the effective runner, compiler, SDK, image, isolation and mount policy, complete source and generated input closure, environment and clocks, diagnostics and declared object outputs. Rebrew must validate that descriptor within its execution boundary and keep control of fallback and session lifetime. Until then, the entire command delegates.

## Cooperative route experiment

Rebrew's single-source and batch verification both hand planned compiler calls to `run_toolchain`. A CMake compiler launcher can help a CMake build, while `rebrew verify` requires this lower boundary. Use a cooperative Rebrew hook when it can describe a compile-only action. Keep the ordinary command, compiler configuration, batch boundaries, local reference comparison, verdicts and metadata handling. One project setting may opt in to the route.

[Rebrew 6.195.0 configuration](https://github.com/maci0/rebrew/blob/v6.195.0/docs/CONFIG.md) makes the existing Recompile HTTP route exclusive with `unshare`. The [toolchain contract](https://github.com/maci0/rebrew/blob/v6.195.0/docs/TOOLCHAIN.md) and the pinned implementation confirm that route bundles and submits single translation units. Guild exercises both batched and individual compiles with the configured Wine backend. Keep the backend and batching by integrating at the local toolchain boundary. Keep compilation streams, real compiler failures and partial batch outputs visible to Rebrew.

Gust passes a private per-build Unix socket to Rebrew. Rebrew sends only exact, declared compile inputs, their sandbox-relative placements, an admitted profile and image digest, effective runner, approved compiler arguments, reproducibility settings, timeout and object outputs. Gust checks the request again and relays it over the trusted worker connection. Each worker independently admits the same compiler image and runner, then stages the action in an isolated directory and runs the pinned compiler. Count slots per worker and reuse its toolchain and verified input blobs. Reject unknown mounts, external paths, link steps and actions whose complete read set is uncertain. Never send the checkout, original reference binaries, metadata, credentials or the caller's environment. Keep the existing local route for unsupported inputs or a failed worker. Cache only successful objects after verification.

First use a synthetic compile-only fixture with a single-file compile and a batch response file. Prove matching objects, diagnostic failures, edited-header invalidation and worker-loss fallback. Then run the actual Wine compiler on one authorized Sortie worker with matching images and run the six-target Guild verification pair. Compare every per-binding verdict with the local baseline and require traces of real remote actions. Once one worker passes, repeat on 20 workers at `-j80`, track concurrency and resource use, and report elapsed time separately from correctness.

The [twenty-worker experiment](../reports/rebrew.md#twenty-worker-guild-result) established verdict parity and showed a throughput regression. Its Rebrew source changes are confined to a draft and are outside the supported stock integration.

## Stock Rebrew worker route

The two entry points are `gust cmake` and `gust rebrew verify`. Guild CMake selects an absolute stock `rebrew build driver cl` command and can set an existing launcher on the CMake target. Verify instead reaches its compiler backend directly. Worker enrollment and matching installed toolchains are operator setup. Gust owns any temporary execution adapter and route selection. Users keep their normal Rebrew command and project metadata.

Investigate the stock container frontend as a shared process boundary. Rebrew exposes the complete admitted invocation to its OCI frontend when the container backend is selected. An adapter must recognize only proven compile actions, preserve existing launchers and exact image and runner selection, and stage only declared inputs. Verify's stock Recompile request format and CMake's stock warm-session launcher are additional supported boundaries with different batching and namespace semantics. Qualify those differences before selecting a route.

Compare stock CMake compilation and the full stock Guild verification separately. Assert effective toolchain, object and verdict parity, diagnostics, worker placement and local recovery. Keep link, resource and archive work under the local driver's control. Never send source trees, reference binaries or the calling environment. A route that cannot preserve the configured backend or compiler's inputs stays local.

## Verification

Guild acceptance requires matched full function verification through the project-pinned CLI and the actual configured backend. Preflight every configured target and use only a permitted runner route. Compare binding counts, verdicts and exit statuses under equally prepared caches. Use a separate project copy and disable promotion. Exercise the full installed CLI command tree through its help surface.

Verify stream, argument, exit and signal parity in subprocess fixtures. Exercise runner selections with stand-ins and compare fresh object bytes on repeated invocations. Compare plain Rebrew and Gust on reachable Guild and HolidayDecomp compile-only subsets. Use a synthetic runner boundary locally, record precisely what it covers and keep game binaries, resources and links outside the benchmark. Keep private inputs and raw logs in scratch storage.
