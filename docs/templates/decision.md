---
kind: template
topic: decisions
audience: contributors, agents
---

# Decision template

Write a decision when there were real alternatives and changing course later would be expensive. The title is the choice, not the question. Use the next free number.

An accepted decision is not rewritten. Replace it with a new one, set the old status to `superseded` and link both ways. See [decision 0004](../decisions/0004-simd-scanner.md) for an example.

```markdown
---
kind: decision
topic: what was decided
audience: contributors
status: accepted
date: YYYY-MM-DD
---

# 0000 · The choice in one line

## Context

What forced a decision, and which alternatives were considered fairly.

## Decision

The choice, stated plainly.

## Consequences

What becomes easier, what becomes harder and what it costs.

## Revisit when

The observation that should reopen this question.
```
