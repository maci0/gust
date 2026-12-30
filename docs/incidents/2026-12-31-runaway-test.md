---
kind: incident
topic: a test that exhausted the machine
audience: contributors, agents
date: 2026-12-31
status: resolved
---

# A runaway test exhausted the machine's memory

## Summary

While session reuse was being developed, its unit tests started copies of themselves without end. The development machine ran out of memory. The kernel ended several of the owner's applications and the agent session that ran the tests. No project data was lost.

## Timeline

All times are local on 2026-12-31.

| Time | Event |
| --- | --- |
| 01:39 | The new fleet tests started for the first time, in parallel with other checks |
| 01:39 to 01:41 | The kernel ran out of memory repeatedly and ended applications |
| 01:43 | Work resumed. The tests were run again before the cause was known, which started a second wave |
| 01:43 | About 30 copies were found and stopped. The load average had passed 800 |
| 01:44 | The cause was fixed and leftover test files were removed |
| 01:45 | Resource limits were added to the headless wrapper |

## Cause

A build hands its worker session to a helper process, the [keeper](../designs/sessions.md). To start one, Gust ran its own executable with the argument `__keep`.

In a unit test, "its own executable" is the test program. Go's test runner ignores unknown arguments, so the copy ran the complete test suite. That started further copies, each of which did the same.

The tests replaced this step with a harmless one. But they restored the original before the last connection was closed, so the real step ran during cleanup.

## Why it was not contained

- Checks ran without any limit on memory or processes.
- The first failure looked like a slow test. It was repeated before checking for leftover processes.

## What changed

| Change | Evidence |
| --- | --- |
| Only the real `gust` program can start a keeper. Any other program refuses | `TestOnlyGustStartsKeepers` in the [keeper tests](../../internal/fleet/keep_test.go) |
| Every headless check runs in its own group with limits for memory and processes | [Wrapper test](../../scripts/headless-test.sh), which starts a deliberate runaway |
| Everything left in that group ends with the check | The same test |
| The rule is part of the project's instructions | [Resource limits](../cookbook/headless.md#resource-limits), [brief](../brief.md) |

## Lessons

1. A program that starts itself needs to know that it really is that program.
2. After an unexplained slowdown or timeout, look for leftover processes before running anything again.
3. Limits belong in the tool that runs the tests, because instructions alone do not stop a process.
