---
kind: cookbook
topic: documentation
audience: contributors, agents
---

# Write and maintain documentation

Documentation is part of a change, not a step after it. A new session has to be able to continue from these pages alone.

## Choose the page

| You want to record | Where it goes |
| --- | --- |
| Something the owner asked for | [The brief](../brief.md) |
| A rule for working in this repository | [AGENTS.md](../../AGENTS.md) |
| What the product must do, and whether it does | The [PRD](../prds/0001-gust.md). A new one starts from [this template](../templates/prd.md) |
| A task, its order or its state | [The plan](../roadmaps/plan.md) |
| How a feature works or will work | A design, from [this template](../templates/design.md) |
| A choice between real alternatives | A decision, from [this template](../templates/decision.md) |
| Steps someone will repeat | A cookbook, from [this template](../templates/cookbook.md) |
| Behavior users rely on | The [command line](../contracts/cli.md) or [configuration](../contracts/configuration.md) contract |
| How the current code fits together | [Architecture](../architecture/build.md) |
| A measurement | A report, from [this template](../templates/report.md) |
| What an outside source says | Research, from [this template](../templates/research.md) |
| Something that went wrong | An incident, from [this template](../templates/incident.md) |
| A term that needs explaining | [The glossary](../glossary.md) |
| What changed for users | [The changelog](../../CHANGELOG.md) |

Each fact has one home. Link to it from other pages.

## Write the page

1. Copy the template and fill in the header. `kind`, `topic` and `audience` are required.
2. Start with the answer or the goal. Explain the background afterwards.
3. Put explanations before a code block. A block contains only commands that can be copied and run.
4. Separate what works today from what is planned. Never describe a plan as if it existed.
5. Give sources and dates for outside claims. Mark anything unverified.
6. Leave out names, accounts, host names and local paths. This repository is public.

## Keep the plan true

- An open task needs a milestone. A finished one needs a link to its evidence.
- When a design's `status` changes, change it in the [index](../INDEX.md#designs) too.
- When you learn that a page is wrong, correct it at once, even in the middle of other work.

## Check it

```sh
scripts/headless.sh go test ./docs
```

The test finds missing index entries, broken links, missing headers, comments in README commands and tasks without a milestone. It also compares the documentation with the program, so a new command, setting, trace event, Make target or package cannot be forgotten.

Check the links to other websites separately, because that needs the network.

```sh
make links
```

Neither check can judge whether a page is useful. Read it once as someone who knows nothing about the change.

## Publish it

Commit documentation as soon as it is ready and push it on its own. In an agent session, use an edit tool so the owner can follow each change. Say that it is done only after the push succeeded.
