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

Even `build driver cl` can select different images or runners, interpret response files and read mounts or generated inputs that are invisible to the outer invocation. A worker route needs the effective runner, compiler, SDK, image, isolation and mount policy, complete source and generated input closure, environment and clocks, diagnostics and declared object outputs. Rebrew keeps control of verification and CMake keeps control of its configured graph.

The target is stock Rebrew through both `gust cmake` and `gust rebrew verify`. The Gust prefix enables distribution when eligible workers already have the matching toolchain. Gust owns worker selection and any private runtime adapter. Rebrew's project requires no remote endpoint or Gust-specific compiler settings.

The [stock OCI probe](../reports/rebrew.md#stock-runtime-boundary) covers both entry points and preserves Verify batching and the CMake compiler launcher. Stock Rebrew calls the OCI frontend only when it selects a container backend. Guild's configured `unshare` backend builds and launches an absolute native helper with a sandbox profile. Switching it to OCI requires demonstrated parity of the image, Wine, compiler paths, mounts and fallback isolation. A runtime adapter must also resolve the compiler's input closure from these mounts before any inputs can be sent to a worker. Delegation remains the supported behavior.

## Sortie worker route

Rebrew's single-source and batch verification both hand planned compiler calls to `run_toolchain`. A CMake compiler launcher can help a CMake build, while `rebrew verify` requires this lower boundary. Use a cooperative Rebrew hook when it can describe a compile-only action. Keep the ordinary command, compiler configuration, batch boundaries, local reference comparison, verdicts and metadata handling. One project setting may opt in to the route.

[Rebrew 6.195.0 configuration](https://github.com/maci0/rebrew/blob/v6.195.0/docs/CONFIG.md) makes the existing Recompile HTTP route exclusive with `unshare`. The [toolchain contract](https://github.com/maci0/rebrew/blob/v6.195.0/docs/TOOLCHAIN.md) and the pinned implementation confirm that route bundles and submits single translation units. Guild exercises both batched and individual compiles with the configured Wine backend. Keep the backend and batching by integrating at the local toolchain boundary. Keep compilation streams, real compiler failures and partial batch outputs visible to Rebrew.

Gust passes a private per-build Unix socket to Rebrew. Rebrew sends only exact, declared compile inputs, their sandbox-relative placements, an admitted profile and image digest, effective runner, approved compiler arguments, reproducibility settings, timeout and object outputs. Gust checks the request again and relays it over the trusted worker connection. Each worker independently admits the same compiler image and runner, then stages the action in an isolated directory and runs the pinned compiler. Count slots per worker and reuse its toolchain and verified input blobs. Reject unknown mounts, external paths, link steps and actions whose complete read set is uncertain. Never send the checkout, original reference binaries, metadata, credentials or the caller's environment. Keep the existing local route for unsupported inputs or a failed worker. Cache only successful objects after verification.

First use a synthetic compile-only fixture with a single-file compile and a batch response file. Prove matching objects, diagnostic failures, edited-header invalidation and worker-loss fallback. Then run the actual Wine compiler on one authorized Sortie worker with matching images and run the six-target Guild verification pair. Compare every per-binding verdict with the local baseline and require traces of real remote actions. Once one worker passes, repeat on 20 workers at `-j80`, track concurrency and resource use, and report elapsed time separately from correctness.

## CMake coordinator

Give `gust cmake` the same private, per-invocation compiler socket as `gust rebrew` when the Gust worker configuration opts into the experimental route. Pass it through the child environment across CMake and Ninja. CMake keeps its real compiler and launcher, including absolute Rebrew driver paths saved in an existing build tree. Reuse an inherited session on nested Gust commands. Suppress it for explicit local or no-cache runs and clean it up when the parent command returns.

This step prepares the launcher side for a Rebrew producer. It leaves the current protocol and worker runner unchanged. The existing draft producer handles Verify's staged actions. CMake still needs a producer that admits the same-path sandbox and its exact input closure. Stock Rebrew 6.195.0 invokes its native helper directly. Its [warm session interface](https://github.com/maci0/rebrew/blob/v6.195.0/src/rebrew/compiler/unshare.py#L1056) is a CMake-only dispatch path and a connected server cannot decline an individual request back to the original runner. [Rebrew PR #152](https://github.com/maci0/rebrew/pull/152) removes the OCI Wine prefix lock bottleneck for eligible compiles, while the native helper bypasses OCI. Keep native parity and a stock Rebrew release with a usable dispatch interface as acceptance requirements.

## Upstream action transport

[Rebrew PR #153](https://github.com/maci0/rebrew/pull/153) defines `REBREW_ACTION_SOCKET` for a private process tree. The draft benchmark socket remains compatible. Gust recognizes the upstream frame by its protocol tag and declines when no slot is free or the action exceeds the admitted limits. Closing the Rebrew connection cancels the worker attempt.

The first executor supports Verify's `/work` layout. A worker receives declared guest paths, the exact compiler command and sandbox environment, and digest-verified input bytes. Host locator paths remain on the client. The worker wire cap is 32 MiB per request and 64 MiB per response. Gust admits up to 64 objects directly under `/work` for Verify and checks the combined decoded object size against 40 MiB. Decline unrecognized environments, invalid worksets, other runner kinds, and incomplete or failed worker results. Rebrew runs declined actions natively.

The proposed CMake extension adds the optional v1 `project_root` field. Treat the root as authoritative and forward it together with `cwd`, argv and guest paths unchanged. Compare it with the local project selected by the launch directory or an explicit CMake build directory. Require `cwd` to be declared and all files and directories to be inside the root. Read only declared, digest-verified inputs whose host locations match their guest paths. Without the field the Verify layout remains `/work`. The upstream executor must bind a private staging directory to the guest project root inside the sandbox and must never create that path on the host. Workers without the extension decline these actions and leave native execution in charge.

Check the Go adapter offline with a fake worker before enabling it on an enrolled worker. Compare exit-0 objects and streams, reject a changed input or wrong image, and verify cancellation. Live acceptance requires the upstream producer and worker command together.

## Verification

Guild acceptance requires matched full function verification through the project-pinned CLI and the actual configured backend. Preflight every configured target and use only a permitted runner route. Compare binding counts, verdicts and exit statuses under equally prepared caches. Use a separate project copy and disable promotion. Exercise the full installed CLI command tree through its help surface.

Verify stream, argument, exit and signal parity in subprocess fixtures. Exercise runner selections with stand-ins and compare fresh object bytes on repeated invocations. Compare plain Rebrew and Gust on reachable Guild and HolidayDecomp compile-only subsets. Use a synthetic runner boundary locally, record precisely what it covers and keep game binaries, resources and links outside the benchmark. Keep private inputs and raw logs in scratch storage.
