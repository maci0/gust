---
kind: incident
topic: a test that exhausted the machine
audience: contributors, agents
date: 2026-12-31
status: resolved
---

# A runaway test exhausted the machine's memory

## Summary

During session-reuse development, unit tests recursively spawned copies of themselves, exhausting memory. The kernel OOM-killed several owner applications and the agent session; no project data was lost.

## Timeline

Local time, 2026-12-31:

| Time | Event |
| --- | --- |
| 01:39 | New fleet tests started alongside other checks |
| 01:39–01:41 | Repeated OOM kills terminated user applications |
| 01:43 | Rerunning tests before root-causing triggered a second wave; ~30 copies stopped (load >800) |
| 01:44 | Root cause fixed; leftover test files removed |
| 01:45 | Memory and process limits added to headless wrapper |

## Cause

Session handoff spawns the [keeper](../designs/sessions.md) by re-executing the current binary with `__keep`. Inside `go test`, the binary is the test executable, which ignores unknown args and re-ran the entire suite recursively. The test stubbed out keeper launch, but restored the real hook before closing the last connection, so cleanup triggered recursion.

## Why it was not contained

- Checks lacked memory and process limits.
- The slowdown looked like a slow test and was rerun before checking for stray processes.

## What changed

| Change | Evidence |
| --- | --- |
| Only the real `gust` binary may start a keeper; other binaries refuse | `TestOnlyGustStartsKeepers` ([keep_test.go](../../internal/fleet/keep_test.go)) |
| Headless checks run in a resource-limited scope (memory + PIDs) and kill leftovers on exit | [headless-test.sh](../../scripts/headless-test.sh) (deliberate runaway test) |
| Documented as standing policy | [Resource limits](../cookbook/headless.md#resource-limits), [brief](../brief.md) |

## Lessons

1. Self-re-executing code must verify it is the intended binary.
2. Check for leftover processes before retrying after unexplained slowdowns or timeouts.
3. Enforce resource limits in the test runner, not only in written instructions.
