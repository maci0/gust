---
kind: template
topic: product requirements
audience: contributors, agents
---

# PRD template

A product requirements document says what users need and how to tell that they got it. It does not explain the implementation. Write one for a new product area, not for each feature. See [PRD 0001](../prds/0001-gust.md) for an example.

Give each requirement an ID that never changes. Update its state in the same commit as the work.

```markdown
---
kind: prd
topic: the product area
audience: users, contributors, agents
status: draft, accepted or superseded
date: YYYY-MM-DD
---

# PRD 0000 · Name

## Problem

What users cannot do today, and what it costs them.

## Users

Who they are, their situation and what they need.

## Requirements

| ID | Requirement | Accepted when | State |
| --- | --- | --- | --- |

## Not goals

What this will not do, and why.

## Measures of success

Numbers today, and the goal.

## Risks

What could make this fail.

## Open questions

What is undecided, and who decides.
```
