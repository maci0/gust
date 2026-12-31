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

## Verification

Guild acceptance requires matched full function verification through the project-pinned CLI and the actual configured backend. Preflight every configured target and use only a permitted runner route. Compare binding counts, verdicts and exit statuses under equally prepared caches. Use a separate project copy and disable promotion. Exercise the full installed CLI command tree through its help surface.

Verify stream, argument, exit and signal parity in subprocess fixtures. Exercise runner selections with stand-ins and compare fresh object bytes on repeated invocations. Compare plain Rebrew and Gust on reachable Guild and HolidayDecomp compile-only subsets. Use a synthetic runner boundary locally, record precisely what it covers and keep game binaries, resources and links outside the benchmark. Keep private inputs and raw logs in scratch storage.
