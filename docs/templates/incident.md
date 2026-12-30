---
kind: template
topic: incidents
audience: contributors, agents
---

# Incident template

Write an incident when something harmed a user, a machine, data or a release. Describe what happened and why, never who is to blame. Name the file `YYYY-MM-DD-topic.md`. See the [runaway test](../incidents/2026-12-31-runaway-test.md) for an example.

```markdown
---
kind: incident
topic: what went wrong
audience: contributors, agents
date: YYYY-MM-DD
status: open or resolved
---

# What happened, in one line

## Summary

The effect, how long it lasted and whether anything was lost.

## Timeline

What was observed and done, with times.

## Cause

The mechanism, proven rather than suspected.

## Why it was not contained

Which safeguard was missing or did not work.

## What changed

Each fix with a link to the test that keeps it in place.

## Lessons

What to do differently in similar work.
```
