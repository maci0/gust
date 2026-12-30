---
kind: template
topic: reports
audience: contributors, agents
---

# Report template

A report preserves a measurement as it was on one day. Do not update its numbers later. Write a new report and link the two. See the [scanner report](../reports/scanner.md) for an example.

```markdown
---
kind: report
topic: what was measured
audience: contributors
date: YYYY-MM-DD
---

# The result as a statement

The main number, what it compares and what it does not show.

## Results

A table with medians, spread and sample counts. Include worse results.

## Setup

Hardware, versions, workload, order of runs and state of the caches.

## Limits

What could make this result different elsewhere.

## Reproduce

The exact commands.
```
