---
kind: design
topic: preserving compiler selection in Autotools, Meson, SCons and BitBake
audience: contributors
status: in progress
---

# Prefix more build commands with Gust

## Goal

Keep the build graph, flags, diagnostics and result under the original tool's control. Reuse [the existing C and C++ route](cpp-workers.md) for eligible compiles without modifying project files.

## Current behavior

[Compiler selection differs by tool](../research/build-tools.md). A temporary PATH during configuration can persist a broken compiler path. A clean SCons action or isolated BitBake task can ignore the outer PATH entirely.

## Design

| Command | Decision |
| --- | --- |
| `gust ./configure` or an explicit path ending in `/configure` | Run the specified script locally with its original arguments, including assignments and host selection. Keep checks local. `gust make` picks up the generated compiler commands. |
| `gust meson` | Wrap named C and C++ drivers during `compile` as for Ninja, including job admission. Other commands, including setup, keep the ordinary environment. |
| `gust scons` | Supply a private SCons site only when normal site discovery would find no site. Use the action environment hook for object builds. A bare compiler must resolve to the same driver in that environment. Copy only required routing values, never the parent environment. Preserve custom settings. |
| `gust bitbake` | Delegate to BitBake with a trace explaining isolation. A separate, opt-in recipe fixture should declare Gust within the task's inputs. Never turn off filtering or rely on a host socket reaching the task. |

## Settings

Use the existing wrapper, worker and trace settings. Add no mandatory project configuration.

## Failure handling

Preserve explicit launchers and absolute compilers. Keep the original command for unsupported site options, conflicting paths, missing wrappers, disabled caching or alias setup failures. Preserve nested Gust handling and worker failure recovery. Leave cache keys and the shim protocol unchanged.

Check the configured Ninja manifest with a bounded dry run before wrapping Meson. If regeneration is requested, pending or uncertain, leave the full command local so program discovery sees durable paths. For SCons, require a single stock compiler action from the object's suffix map. Leave unrelated builder commands alone even when they use a C source and an object target.

## Implementation steps

1. Add command dispatch, completion, help, local delegation reasons, worker admission and the SCons hook. Test command arguments, bypass, wrapper settings, paths, existing sites, nested calls, status and missing tools.
2. Compare the installed tools against plain builds with a public C/C++ fixture. Assert object and program bytes, worker names, replay, invalidation and failures. Check generated trees still work outside Gust.
3. Document limits and measured wall time and resource use.

## Checks

Require a remote event for each expected source on cold builds, a hit after deleting outputs, a fresh compile after changing an input and the native error on invalid code. Test BitBake separately where a real task runner is available.

## Measurement

Record the installed versions, cold and warm wall time, CPU and memory alongside a plain build of the same inputs. Keep timing separate from correctness.

## Out of scope

Full distributions, alternative backends and new compiler families need their own qualification.
