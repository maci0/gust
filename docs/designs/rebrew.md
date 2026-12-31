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

## Verification

Guild acceptance requires matched full function verification through the project-pinned CLI and the actual configured backend. Preflight every configured target and use only a permitted runner route. Compare binding counts, verdicts and exit statuses under equally prepared caches. Use a separate project copy and disable promotion. Exercise the full installed CLI command tree through its help surface.

Verify stream, argument, exit and signal parity in subprocess fixtures. Exercise runner selections with stand-ins and compare fresh object bytes on repeated invocations. Compare plain Rebrew and Gust on reachable Guild and HolidayDecomp compile-only subsets. Use a synthetic runner boundary locally, record precisely what it covers and keep game binaries, resources and links outside the benchmark. Keep private inputs and raw logs in scratch storage.
